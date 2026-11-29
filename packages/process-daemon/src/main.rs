fn main() {
    if let Err(error) = bellucode_terminal::client::run_cli() {
        eprintln!("error: {error:#}");
        std::process::exit(1);
    }
}
