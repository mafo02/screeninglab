use screeninglab_rust_node::node::{Node, serve};
use std::{net::SocketAddr, time::Duration};

fn main() {
    let mut builder = tokio::runtime::Builder::new_multi_thread();
    builder.enable_all();
    let runtime = match builder.build() {
        Ok(runtime) => runtime,
        Err(error) => {
            eprintln!("runtime setup failed: {error}");
            std::process::exit(3)
        }
    };
    let result = runtime.block_on(run());
    runtime.shutdown_timeout(Duration::from_secs(1));
    if let Err((code, message)) = result {
        eprintln!("{message}");
        std::process::exit(code);
    }
}

async fn run() -> Result<(), (i32, String)> {
    let mut node_id = String::new();
    let mut host = "127.0.0.1".to_owned();
    let mut port = "8081".to_owned();
    let mut repository_url = "http://127.0.0.1:8080".to_owned();
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        let Some(value) = args.next() else {
            eprintln!("missing value for {arg}");
            return Err((2, format!("missing value for {arg}")));
        };
        match arg.as_str() {
            "--node-id" => node_id = value,
            "--host" => host = value,
            "--port" => port = value,
            "--repository-url" => repository_url = value,
            _ => {
                eprintln!("unknown argument {arg}");
                return Err((2, format!("unknown argument {arg}")));
            }
        }
    }
    if node_id.is_empty() {
        eprintln!("--node-id is required");
        return Err((2, "--node-id is required".into()));
    }
    let address: SocketAddr = match format!("{host}:{port}").parse() {
        Ok(v) => v,
        Err(_) => return Err((2, "invalid listen address".into())),
    };
    let node = match Node::new(node_id, repository_url) {
        Ok(n) => n,
        Err(e) => return Err((3, format!("node setup failed: {e}"))),
    };
    serve(node, address)
        .await
        .map_err(|e| (4, format!("node server failed: {e}")))
}
