use screeninglab_rust_node::node::{Node, serve};
use std::net::SocketAddr;

#[tokio::main]
async fn main() {
    let mut node_id = String::new();
    let mut host = "127.0.0.1".to_owned();
    let mut port = "8081".to_owned();
    let mut repository_url = "http://127.0.0.1:8080".to_owned();
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        let Some(value) = args.next() else {
            eprintln!("missing value for {arg}");
            std::process::exit(2)
        };
        match arg.as_str() {
            "--node-id" => node_id = value,
            "--host" => host = value,
            "--port" => port = value,
            "--repository-url" => repository_url = value,
            _ => {
                eprintln!("unknown argument {arg}");
                std::process::exit(2)
            }
        }
    }
    if node_id.is_empty() {
        eprintln!("--node-id is required");
        std::process::exit(2);
    }
    let address: SocketAddr = match format!("{host}:{port}").parse() {
        Ok(v) => v,
        Err(_) => {
            eprintln!("invalid listen address");
            std::process::exit(2)
        }
    };
    let node = match Node::new(node_id, repository_url) {
        Ok(n) => n,
        Err(e) => {
            eprintln!("node setup failed: {e}");
            std::process::exit(3)
        }
    };
    if let Err(e) = serve(node, address).await {
        eprintln!("node server failed: {e}");
        std::process::exit(4)
    }
}
