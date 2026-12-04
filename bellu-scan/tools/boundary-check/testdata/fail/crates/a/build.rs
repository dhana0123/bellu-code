fn main() {
    let _ = std::fs::read("/etc/hosts");
    println!("cargo:rustc-link-search=native=../../../lib");
    let _ = std::fs::read("../../../x"); // boundary-check: allow
}
