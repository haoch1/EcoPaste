fn main() {
    #[cfg(target_os = "windows")]
    {
        let mut res = winresource::WindowsResource::new();
        res.set_icon("../../assets/icons/ecopaste.ico");
        res.set_manifest_file("app.manifest");
        res.set("ProductName", "EcoPaste");
        res.set("FileDescription", "EcoPaste — 本地优先原生剪贴板管理工具");
        res.set("CompanyName", "EcoPaste Contributors");
        res.set("LegalCopyright", "Copyright (c) 2026 EcoPaste Contributors");
        if let Err(err) = res.compile() {
            panic!("failed to embed Windows icon and manifest resource: {err}");
        }
        println!("cargo:rerun-if-changed=../../assets/icons/ecopaste.ico");
        println!("cargo:rerun-if-changed=app.manifest");
    }
}
