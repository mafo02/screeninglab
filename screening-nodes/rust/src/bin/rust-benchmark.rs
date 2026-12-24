fn main() {
    if let Err((code, message)) = screeninglab_rust_node::runner::entry() {
        eprintln!("{message}");
        std::process::exit(code)
    }
}
