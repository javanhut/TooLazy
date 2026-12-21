fn main() {
    // Or the library would carry the path of the folder it was built in.
    if std::env::var("CARGO_CFG_TARGET_OS").unwrap() == "macos" {
        println!("cargo:rustc-cdylib-link-arg=-Wl,-install_name,@rpath/TooLazyUI.dylib");
    }
}
