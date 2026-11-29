// swift-tools-version: 5.9
import PackageDescription

let package = Package(
    name: "AIGrader",
    platforms: [.macOS(.v14)],
    products: [
        .executable(name: "AIGrader", targets: ["AIGrader"]),
        .library(name: "GraderKit", targets: ["GraderKit"])
    ],
    targets: [
        .target(name: "GraderKit"),
        .executableTarget(name: "AIGrader", dependencies: ["GraderKit"]),
        .testTarget(name: "GraderKitTests", dependencies: ["GraderKit"])
    ]
)
