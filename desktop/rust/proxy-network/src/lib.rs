//! TCP reachability and explicit HTTP proxy testing. No proxy environment
//! lookup, direct target fallback, process control or configuration mutation.
#![forbid(unsafe_code)]

pub mod http_proxy;

use std::{future::Future, io, time::Duration};

use tokio::{
    net::{TcpStream, lookup_host},
    time::{sleep, timeout},
};

const CONNECT_TIMEOUT: Duration = Duration::from_millis(450);
const FALLBACK_DELAY: Duration = Duration::from_millis(300);

/// Match the existing Go reachable predicate. Invalid or empty endpoints are
/// false, including an omitted optional SOCKS endpoint. The one deadline covers
/// DNS and connecting; a successful socket is dropped without sending payload.
pub async fn reachable(endpoint: &str) -> bool {
    if proxy_core::endpoint::validate_endpoint(endpoint, false).is_err() {
        return false;
    }
    let Some((host, port)) = endpoint.rsplit_once(':') else {
        return false;
    };
    let Ok(port) = port.parse::<u16>() else {
        return false;
    };
    // The validator intentionally accepts bracketed DNS and +/zero-prefixed
    // decimal ports like Go. Resolve the validated host, not a second parser's
    // stricter interpretation of the original host:port spelling.
    let host = host
        .strip_prefix('[')
        .and_then(|host| host.strip_suffix(']'))
        .unwrap_or(host);
    within_budget(connect(host, port)).await
}

async fn connect(host: &str, port: u16) -> io::Result<TcpStream> {
    let addresses: Vec<_> = lookup_host((host, port)).await?.collect();
    let first = addresses
        .first()
        .ok_or_else(|| io::Error::from(io::ErrorKind::NotFound))?;
    let first_is_v4 = first.ip().to_canonical().is_ipv4();
    let (primary, fallback): (Vec<_>, Vec<_>) = addresses
        .into_iter()
        .partition(|address| address.ip().to_canonical().is_ipv4() == first_is_v4);
    if fallback.is_empty() {
        return TcpStream::connect(primary.as_slice()).await;
    }
    // Go Dialer's default dual-stack policy: keep address order within each
    // family, start the other family after 300ms (or primary failure), and drop
    // the losing connection future. Callers bound DNS and both races together
    // (450ms for reachability; 10s total for an explicit HTTP proxy request).
    race(
        TcpStream::connect(primary.as_slice()),
        TcpStream::connect(fallback.as_slice()),
    )
    .await
}

async fn race<T>(
    primary: impl Future<Output = io::Result<T>>,
    fallback: impl Future<Output = io::Result<T>>,
) -> io::Result<T> {
    tokio::pin!(primary);
    tokio::select! {
        result = &mut primary => return match result {
            Ok(value) => Ok(value),
            Err(_) => fallback.await,
        },
        _ = sleep(FALLBACK_DELAY) => {},
    }
    tokio::pin!(fallback);
    tokio::select! {
        result = &mut primary => match result {
            Ok(value) => Ok(value),
            Err(error) => fallback.await.map_err(|_| error),
        },
        result = &mut fallback => match result {
            Ok(value) => Ok(value),
            Err(_) => primary.await,
        },
    }
}

async fn within_budget<T>(connect: impl Future<Output = io::Result<T>>) -> bool {
    matches!(timeout(CONNECT_TIMEOUT, connect).await, Ok(Ok(_)))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::{
        Arc,
        atomic::{AtomicBool, Ordering},
    };
    use tokio::{io::AsyncReadExt, net::TcpListener};

    #[tokio::test]
    async fn accepts_go_endpoint_spellings_without_sending_payload() -> io::Result<()> {
        let listener = TcpListener::bind("127.0.0.1:0").await?;
        let port = listener.local_addr()?.port();
        for host in ["127.0.0.1", "localhost", "[localhost]", "LOCALHOST"] {
            for suffix in [port.to_string(), format!("+{port}"), format!("000{port}")] {
                assert!(reachable(&format!("{host}:{suffix}")).await);
                let (mut accepted, _) = listener.accept().await?;
                let mut byte = [0];
                // EOF confirms the successful socket was closed and no
                // protocol bytes were written, rather than left idle.
                assert_eq!(
                    timeout(Duration::from_secs(1), accepted.read(&mut byte)).await??,
                    0
                );
            }
        }
        Ok(())
    }

    #[tokio::test]
    async fn supports_ipv6_loopback() -> io::Result<()> {
        let listener = TcpListener::bind("[::1]:0").await?;
        assert!(reachable(&listener.local_addr()?.to_string()).await);
        Ok(())
    }

    #[tokio::test]
    async fn closed_and_invalid_endpoints_are_false() -> io::Result<()> {
        let listener = TcpListener::bind("127.0.0.1:0").await?;
        let closed = listener.local_addr()?.to_string();
        drop(listener);
        for endpoint in [
            "",
            "bad",
            "127.0.0.1:0",
            "localhost:65536",
            "localhost:-1",
            "http://localhost:80",
            "host name:80",
            "localhost:80/path",
            &closed,
        ] {
            assert!(!reachable(endpoint).await, "{endpoint}");
        }
        Ok(())
    }

    struct PendingDrop(Arc<AtomicBool>);
    impl Drop for PendingDrop {
        fn drop(&mut self) {
            self.0.store(true, Ordering::SeqCst);
        }
    }
    async fn pending_connection(dropped: Arc<AtomicBool>) -> io::Result<()> {
        let _guard = PendingDrop(dropped);
        std::future::pending().await
    }

    #[tokio::test(start_paused = true)]
    async fn deadline_includes_a_pending_lookup_or_connection() {
        let dropped = Arc::new(AtomicBool::new(false));
        let started = tokio::time::Instant::now();
        assert!(!within_budget(pending_connection(dropped.clone())).await);
        assert_eq!(started.elapsed(), CONNECT_TIMEOUT);
        assert!(dropped.load(Ordering::SeqCst));
    }

    #[tokio::test]
    async fn dropping_a_request_drops_its_pending_connection_future() {
        let dropped = Arc::new(AtomicBool::new(false));
        let mut request = Box::pin(within_budget(pending_connection(dropped.clone())));
        tokio::select! {
            biased;
            _ = &mut request => panic!("pending connection returned before cancellation"),
            _ = tokio::task::yield_now() => {},
        }
        drop(request);
        assert!(dropped.load(Ordering::SeqCst));
    }

    #[tokio::test(start_paused = true)]
    async fn dual_stack_fallback_starts_after_go_head_start_and_drops_loser() {
        let dropped = Arc::new(AtomicBool::new(false));
        let start = tokio::time::Instant::now();
        assert!(within_budget(race(pending_connection(dropped.clone()), async { Ok(()) })).await);
        assert_eq!(start.elapsed(), FALLBACK_DELAY);
        assert!(dropped.load(Ordering::SeqCst));
    }

    #[tokio::test(start_paused = true)]
    async fn failed_primary_starts_other_family_immediately() {
        let start = tokio::time::Instant::now();
        assert!(
            within_budget(race(
                async { Err(io::Error::from(io::ErrorKind::ConnectionRefused)) },
                async { Ok(()) }
            ))
            .await
        );
        assert_eq!(start.elapsed(), Duration::ZERO);
    }

    #[tokio::test(start_paused = true)]
    async fn fast_primary_never_polls_other_family() {
        let polled = Arc::new(AtomicBool::new(false));
        let state = polled.clone();
        assert!(
            within_budget(race(async { Ok(()) }, async move {
                state.store(true, Ordering::SeqCst);
                Ok(())
            }))
            .await
        );
        assert!(!polled.load(Ordering::SeqCst));
    }

    #[tokio::test(start_paused = true)]
    async fn failed_fallback_does_not_hide_pending_primary_success() {
        let start = tokio::time::Instant::now();
        let primary = async {
            sleep(Duration::from_millis(350)).await;
            Ok(())
        };
        let fallback = async { Err(io::Error::from(io::ErrorKind::ConnectionRefused)) };
        assert!(within_budget(race(primary, fallback)).await);
        assert_eq!(start.elapsed(), Duration::from_millis(350));
    }

    #[tokio::test(start_paused = true)]
    async fn failed_primary_does_not_hide_pending_fallback_success() {
        let start = tokio::time::Instant::now();
        let primary = async {
            sleep(Duration::from_millis(320)).await;
            Err(io::Error::from(io::ErrorKind::ConnectionRefused))
        };
        let fallback = async {
            sleep(Duration::from_millis(50)).await;
            Ok(())
        };
        assert!(within_budget(race(primary, fallback)).await);
        assert_eq!(start.elapsed(), Duration::from_millis(350));
    }
}
