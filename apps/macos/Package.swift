// swift-tools-version: 5.9
import Foundation
import PackageDescription

let rustLibDir = ProcessInfo.processInfo.environment["ECOPASTE_RUST_LIB_DIR"]
    ?? "../../target/release"

let package = Package(
    name: "EcoPasteMacOS",
    platforms: [
        .macOS(.v14),
    ],
    products: [
        .executable(name: "EcoPasteMacOS", targets: ["EcoPasteMacOS"]),
    ],
    targets: [
        .target(
            name: "ecopaste_ffiFFI",
            path: "Sources/ecopaste_ffiFFI",
            publicHeadersPath: "include"
        ),
        .executableTarget(
            name: "EcoPasteMacOS",
            dependencies: ["ecopaste_ffiFFI"],
            path: "Sources/EcoPasteMacOS",
            linkerSettings: [
                .unsafeFlags(["-L\(rustLibDir)"]),
                .linkedLibrary("ecopaste_ffi"),
                .linkedFramework("AppKit"),
                .linkedFramework("Carbon"),
                .linkedFramework("CoreGraphics"),
                .linkedFramework("Foundation"),
                .linkedFramework("Security"),
                .linkedFramework("SystemConfiguration"),
            ]
        ),
    ]
)
