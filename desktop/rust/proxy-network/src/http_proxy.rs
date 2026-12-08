//! Go TestHTTPProxy adapter. Production callers cannot choose a test target or
//! trust root; only the explicit proxy is resolved and connected locally.

use std::{
    io,
    net::IpAddr,
    pin::Pin,
    task::{Context, Poll},
    time::Duration,
};

use http_body_util::Empty;
use hyper::{Request, Uri, body::Bytes, client::conn::http1};
use hyper_util::rt::TokioIo;
use serde::Serialize;
use tokio::{
    io::{AsyncRead, AsyncWrite, ReadBuf},
    sync::oneshot,
    task::JoinHandle,
    time::{Instant, timeout},
};

pub const TARGET: &str = "https://www.gstatic.com/generate_204";
const TOTAL_TIMEOUT: Duration = Duration::from_secs(10);
const TLS_TIMEOUT: Duration = Duration::from_secs(5);
const HEADER_TIMEOUT: Duration = Duration::from_secs(8);
type Error = Box<dyn std::error::Error + Send + Sync>;

#[cfg(test)]
mod tests;

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ProbeResult {
    pub endpoint: String,
    pub target: String,
    pub success: bool,
    pub message: String,
    pub duration_ms: u64,
    pub checked_at: String,
}

pub async fn test_http_proxy(http: &str, socks: &str) -> Result<ProbeResult, String> {
    probe(http, socks, TARGET, None).await
}

// Separate from IPC, compiled only for loopback differential tests. Trust is
// local to this TLS connector; this never writes Keychain or disables checks.
#[cfg(any(test, feature = "test-support"))]
pub async fn calibrate(
    http: &str,
    socks: &str,
    target: &str,
    root_pem: Option<&[u8]>,
) -> Result<ProbeResult, String> {
    probe(http, socks, target, root_pem).await
}

async fn probe(
    http: &str,
    socks: &str,
    target: &str,
    root_pem: Option<&[u8]>,
) -> Result<ProbeResult, String> {
    proxy_core::endpoint::validate_endpoint(http, false).map_err(|e| format!("HTTP: {e}"))?;
    proxy_core::endpoint::validate_endpoint(socks, true).map_err(|e| format!("SOCKS: {e}"))?;
    let (host, port) = proxy_address(http)?;
    let start = Instant::now();
    let checked_at = time::OffsetDateTime::now_utc()
        .format(&time::format_description::well_known::Rfc3339)
        .map_err(|_| "无法读取当前时间")?;
    let response = match timeout(TOTAL_TIMEOUT, request(host, port, target, root_pem)).await {
        Ok(value) => value,
        Err(_) => {
            Err(io::Error::new(io::ErrorKind::TimedOut, "代理测试总请求超时（10 秒）").into())
        }
    };
    let (success, message) = match response {
        Ok(status) => (status == 204, format!("测试目标返回 HTTP {status}")),
        Err(error) => (false, error.to_string()),
    };
    Ok(ProbeResult {
        endpoint: format!("http://{http}"),
        target: target.into(),
        success,
        message,
        duration_ms: start.elapsed().as_millis() as u64,
        checked_at,
    })
}

fn proxy_address(endpoint: &str) -> Result<(&str, u16), String> {
    let (host, port) = endpoint.rsplit_once(':').ok_or("缺少代理端口")?;
    // Go's endpoint validator accepts more than net/url.Parse. Keep the latter
    // failures in the error channel, before attempting a network request.
    if !port.bytes().all(|byte| byte.is_ascii_digit()) {
        return Err(format!(
            "parse \"http://{endpoint}\": invalid port \":{port}\" after host"
        ));
    }
    let host = if let Some(host) = host.strip_prefix('[').and_then(|h| h.strip_suffix(']')) {
        host.parse::<IpAddr>()
            .map_err(|_| format!("parse \"http://{endpoint}\": invalid host"))?;
        host
    } else {
        host
    };
    Ok((host, port.parse().map_err(|_| "代理端口无效")?))
}

async fn request(
    proxy_host: &str,
    proxy_port: u16,
    target: &str,
    root_pem: Option<&[u8]>,
) -> Result<u16, Error> {
    let uri: Uri = target.parse()?;
    let host = uri.host().ok_or("目标缺少主机名")?;
    let authority = uri.authority().ok_or("目标缺少地址")?.as_str();
    let socket = super::connect(proxy_host, proxy_port).await?;
    match uri.scheme_str() {
        Some("http") => get(socket, uri.clone(), authority).await,
        Some("https") => {
            let tunnel_authority = if uri.port_u16().is_some() {
                authority.to_owned()
            } else {
                format!("{host}:443")
            };
            let (mut sender, connection) =
                http1::handshake::<_, Empty<Bytes>>(TokioIo::new(socket)).await?;
            let _driver = Driver(tokio::spawn(async move {
                let _ = connection.with_upgrades().await;
            }));
            let connect = Request::builder()
                .method("CONNECT")
                .uri(&tunnel_authority)
                .header("Host", &tunnel_authority)
                .body(Empty::new())?;
            let response = sender.send_request(connect).await?;
            if response.status() != 200 {
                return Err(
                    format!("HTTP 代理 CONNECT 返回 HTTP {}", response.status().as_u16()).into(),
                );
            }
            let tunnel = hyper::upgrade::on(response).await?;
            let mut tls = native_tls::TlsConnector::builder();
            if let Some(pem) = root_pem {
                tls.add_root_certificate(native_tls::Certificate::from_pem(pem)?);
            }
            let tls = tokio_native_tls::TlsConnector::from(tls.build()?);
            let stream = timeout(
                TLS_TIMEOUT,
                tls.connect(host.trim_matches(['[', ']']), TokioIo::new(tunnel)),
            )
            .await
            .map_err(|_| io::Error::new(io::ErrorKind::TimedOut, "TLS 握手超时（5 秒）"))??;
            let path: Uri = uri
                .path_and_query()
                .map_or("/", |path| path.as_str())
                .parse()?;
            get(stream, path, authority).await
        }
        _ => Err("不支持的测试协议".into()),
    }
}

async fn get<T: AsyncRead + AsyncWrite + Unpin + Send + 'static>(
    stream: T,
    uri: Uri,
    host: &str,
) -> Result<u16, Error> {
    let (written, flushed) = oneshot::channel();
    let stream = RequestFlush {
        inner: stream,
        written: Some(written),
        has_bytes: false,
    };
    let (mut sender, connection) =
        http1::handshake::<_, Empty<Bytes>>(TokioIo::new(stream)).await?;
    let _driver = Driver(tokio::spawn(async move {
        let _ = connection.await;
    }));
    let request = Request::builder()
        .method("GET")
        .uri(uri)
        .header("Host", host)
        .header("Connection", "close")
        .body(Empty::new())?;
    let response = sender.send_request(request);
    tokio::pin!(response);
    // Go starts ResponseHeaderTimeout after the complete request is written.
    // Slow request writes remain bounded by the outer total deadline only.
    let response = tokio::select! {
        value = &mut response => value?,
        _ = flushed => timeout(HEADER_TIMEOUT, response).await
            .map_err(|_| io::Error::new(io::ErrorKind::TimedOut, "等待响应头超时（8 秒）"))??,
    };
    // Drop without polling Incoming: neither redirects nor response bodies are
    // fetched. The owned driver aborts on completion or caller cancellation.
    Ok(response.status().as_u16())
}

struct Driver(JoinHandle<()>);
impl Drop for Driver {
    fn drop(&mut self) {
        self.0.abort();
    }
}

struct RequestFlush<T> {
    inner: T,
    written: Option<oneshot::Sender<()>>,
    has_bytes: bool,
}
impl<T: AsyncRead + Unpin> AsyncRead for RequestFlush<T> {
    fn poll_read(
        mut self: Pin<&mut Self>,
        cx: &mut Context<'_>,
        buf: &mut ReadBuf<'_>,
    ) -> Poll<io::Result<()>> {
        Pin::new(&mut self.inner).poll_read(cx, buf)
    }
}
impl<T: AsyncWrite + Unpin> AsyncWrite for RequestFlush<T> {
    fn poll_write(
        mut self: Pin<&mut Self>,
        cx: &mut Context<'_>,
        buf: &[u8],
    ) -> Poll<io::Result<usize>> {
        let result = Pin::new(&mut self.inner).poll_write(cx, buf);
        if matches!(result, Poll::Ready(Ok(n)) if n > 0) {
            self.has_bytes = true;
        }
        result
    }
    fn poll_flush(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<io::Result<()>> {
        let result = Pin::new(&mut self.inner).poll_flush(cx);
        if matches!(result, Poll::Ready(Ok(())))
            && self.has_bytes
            && let Some(written) = self.written.take()
        {
            let _ = written.send(());
        }
        result
    }
    fn poll_shutdown(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<io::Result<()>> {
        Pin::new(&mut self.inner).poll_shutdown(cx)
    }
}
