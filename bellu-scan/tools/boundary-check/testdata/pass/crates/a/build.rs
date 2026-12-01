fn main() {
    println!("cargo:rerun-if-changed=../../schema/report.json");
    let _ = std::fs::read("data/table.txt");
}
