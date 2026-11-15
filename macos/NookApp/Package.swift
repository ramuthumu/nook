// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "NookApp",
    platforms: [
        .macOS(.v14)
    ],
    products: [
        .executable(name: "NookApp", targets: ["NookApp"])
    ],
    dependencies: [
        .package(url: "https://github.com/migueldeicaza/SwiftTerm.git", from: "1.2.0")
    ],
    targets: [
        .executableTarget(
            name: "NookApp",
            dependencies: [
                .product(name: "SwiftTerm", package: "SwiftTerm")
            ],
            swiftSettings: [
                .swiftLanguageMode(.v5)
            ]
        )
    ]
)
