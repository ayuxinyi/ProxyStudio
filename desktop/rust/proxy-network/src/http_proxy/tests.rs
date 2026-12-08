use super::*;
use tokio::{
    io::{AsyncReadExt, AsyncWriteExt},
    net::TcpListener,
};

#[tokio::test]
async fn validation_precedes_url_parsing_and_network() {
    assert!(
        test_http_proxy("bad", "bad")
            .await
            .unwrap_err()
            .starts_with("HTTP:")
    );
    assert!(
        test_http_proxy("localhost:+80", "bad")
            .await
            .unwrap_err()
            .starts_with("SOCKS:")
    );
    assert!(
        test_http_proxy("localhost:+80", "")
            .await
            .unwrap_err()
            .contains("invalid port")
    );
    assert!(
        test_http_proxy("[localhost]:80", "")
            .await
            .unwrap_err()
            .contains("invalid host")
    );
}

async fn read_headers(stream: &mut tokio::net::TcpStream) -> io::Result<String> {
    let mut bytes = Vec::new();
    while !bytes.ends_with(b"\r\n\r\n") {
        bytes.push(stream.read_u8().await?);
        assert!(bytes.len() < 8192);
    }
    Ok(String::from_utf8(bytes).expect("request headers"))
}

#[tokio::test]
async fn dropping_a_pending_probe_closes_its_owned_driver_socket() -> Result<(), Error> {
    for phase in ["headers", "connect", "tls"] {
        let listener = TcpListener::bind("127.0.0.1:0").await?;
        let endpoint = listener.local_addr()?.to_string();
        let target = if phase == "headers" {
            "http://target.invalid/test"
        } else {
            "https://target.invalid/test"
        };
        let task = tokio::spawn(async move { calibrate(&endpoint, "", target, None).await });
        let (mut stream, _) = listener.accept().await?;
        let headers = read_headers(&mut stream).await?;
        assert!(headers.starts_with(if phase == "headers" {
            "GET http://target.invalid/test HTTP/1.1"
        } else {
            "CONNECT target.invalid:443 HTTP/1.1"
        }));
        if phase == "tls" {
            stream.write_all(b"HTTP/1.1 200 OK\r\n\r\n").await?;
            // Wait until the client is inside its TLS handshake, then cancel.
            let mut bytes = [0; 4096];
            assert!(timeout(Duration::from_secs(1), stream.read(&mut bytes)).await?? > 0);
        }
        task.abort();
        assert!(task.await.unwrap_err().is_cancelled());
        let mut tail = Vec::new();
        timeout(Duration::from_secs(1), stream.read_to_end(&mut tail)).await??;
        if phase != "tls" {
            assert!(tail.is_empty());
        }
    }
    Ok(())
}

#[tokio::test]
async fn response_headers_finish_without_waiting_for_or_reading_the_body() -> Result<(), Error> {
    let listener = TcpListener::bind("127.0.0.1:0").await?;
    let endpoint = listener.local_addr()?.to_string();
    let server = tokio::spawn(async move {
        let (mut stream, _) = listener.accept().await?;
        read_headers(&mut stream).await?;
        stream.write_all(b"HTTP/1.1 302 Found\r\nLocation: http://must-not-follow.invalid/\r\nContent-Length: 99999999\r\n\r\n").await?;
        assert_eq!(
            timeout(Duration::from_secs(1), stream.read_u8())
                .await?
                .unwrap_err()
                .kind(),
            io::ErrorKind::UnexpectedEof
        );
        Ok::<_, Error>(())
    });
    let result = calibrate(&endpoint, "", "http://target.invalid/test", None).await?;
    assert!(!result.success);
    assert_eq!(result.message, "测试目标返回 HTTP 302");
    server.await??;
    Ok(())
}

#[tokio::test]
async fn flush_signal_follows_written_bytes_and_flush() -> Result<(), Error> {
    let (stream, mut peer) = tokio::io::duplex(16);
    let (tx, mut rx) = oneshot::channel();
    let mut stream = RequestFlush {
        inner: stream,
        written: Some(tx),
        has_bytes: false,
    };
    stream.flush().await?;
    assert!(matches!(
        rx.try_recv(),
        Err(oneshot::error::TryRecvError::Empty)
    ));
    stream.write_all(b"GET / HTTP/1.0").await?;
    assert!(matches!(
        rx.try_recv(),
        Err(oneshot::error::TryRecvError::Empty)
    ));
    stream.flush().await?;
    rx.await?;
    let mut bytes = [0; 14];
    peer.read_exact(&mut bytes).await?;
    assert_eq!(&bytes, b"GET / HTTP/1.0");
    Ok(())
}
