import AppKit
import Foundation

struct NookStatusSummary: Decodable {
    let state: String
    let network: String
    let repos: [String]
}

enum NookNetworkMode: String, CaseIterable, Identifiable {
    case lan = "lan"
    case lanPlus = "lan+"
    case internet = "internet"

    var id: String { rawValue }

    var label: String {
        switch self {
        case .lan: return "LAN"
        case .lanPlus: return "LAN+"
        case .internet: return "Internet"
        }
    }

    var subtitle: String {
        switch self {
        case .lan: return "Strict LAN-only (public internet blocked)"
        case .lanPlus: return "LAN + Internet allowed"
        case .internet: return "Internet only (private LAN blocked)"
        }
    }
}

enum NookTab: String, CaseIterable, Identifiable {
    case codex = "codex"
    case agy = "agy"
    case shell = "shell"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .codex: return "Codex"
        case .agy: return "Antigravity"
        case .shell: return "Shell"
        }
    }

    var icon: String {
        switch self {
        case .codex: return "sparkles"
        case .agy: return "bolt.horizontal.circle"
        case .shell: return "terminal"
        }
    }
}

final class NookViewModel: ObservableObject {
    @Published var vmState: String = "checking"
    @Published var networkMode: NookNetworkMode = .lan
    @Published var repos: [String] = []
    @Published var isBusy: Bool = false
    @Published var statusBanner: String = "No host folders or SSH agent shared"
    @Published var selectedTab: NookTab = .codex
    @Published var restartToken: [NookTab: Int] = [.codex: 0, .agy: 0, .shell: 0]
    @Published var showExportSheet: Bool = false
    @Published var fontSize: CGFloat = 13.0

    let nookBinaryPath: String
    private var timer: Timer?

    init() {
        self.nookBinaryPath = Self.resolveNookBinary()
        refreshStatus()
        timer = Timer.scheduledTimer(withTimeInterval: 4.0, repeats: true) { [weak self] _ in
            self?.refreshStatus()
        }
    }

    deinit {
        timer?.invalidate()
    }

    static func resolveNookBinary() -> String {
        if let envPath = ProcessInfo.processInfo.environment["NOOK_BIN"],
           FileManager.default.isExecutableFile(atPath: envPath) {
            return envPath
        }
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let candidates = [
            Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/nook").path,
            "\(home)/.local/bin/nook",
            "/usr/local/bin/nook"
        ]
        for candidate in candidates where FileManager.default.isExecutableFile(atPath: candidate) {
            return candidate
        }
        return "\(home)/.local/bin/nook"
    }

    static func enrichedPATH() -> String {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let extra = [
            "\(home)/.local/bin",
            "/opt/homebrew/bin",
            "/usr/local/bin",
            "/usr/bin",
            "/bin",
            "/usr/sbin",
            "/sbin"
        ]
        let existing = ProcessInfo.processInfo.environment["PATH"] ?? ""
        return (extra + [existing]).filter { !$0.isEmpty }.joined(separator: ":")
    }

    func refreshStatus() {
        let bin = nookBinaryPath
        DispatchQueue.global(qos: .utility).async { [weak self] in
            let result = Self.runCommand(bin, args: ["status", "--summary"])
            guard result.exitCode == 0,
                  let data = result.stdout.data(using: .utf8),
                  let decoded = try? JSONDecoder().decode(NookStatusSummary.self, from: data) else {
                return
            }
            DispatchQueue.main.async {
                guard let self else { return }
                self.vmState = decoded.state
                if let mode = NookNetworkMode(rawValue: decoded.network) {
                    self.networkMode = mode
                }
                self.repos = decoded.repos
            }
        }
    }

    func setNetworkMode(_ mode: NookNetworkMode) {
        guard !isBusy else { return }
        let previous = networkMode
        networkMode = mode
        isBusy = true
        statusBanner = "Switching network policy to \(mode.label)…"
        let bin = nookBinaryPath
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let res = Self.runCommand(bin, args: ["network", mode.rawValue])
            DispatchQueue.main.async {
                guard let self else { return }
                self.isBusy = false
                if res.exitCode == 0 {
                    self.statusBanner = mode.subtitle
                    self.refreshStatus()
                } else {
                    self.networkMode = previous
                    self.statusBanner = "Network switch failed: \(res.stderr.trimmingCharacters(in: .whitespacesAndNewlines))"
                }
            }
        }
    }

    func toggleVMState() {
        guard !isBusy else { return }
        isBusy = true
        let stopping = (vmState == "running")
        statusBanner = stopping ? "Stopping Nook VM…" : "Starting Nook VM…"
        let bin = nookBinaryPath
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let res = Self.runCommand(bin, args: [stopping ? "stop" : "start"])
            DispatchQueue.main.async {
                guard let self else { return }
                self.isBusy = false
                if res.exitCode == 0 {
                    self.statusBanner = stopping ? "Nook VM stopped" : "Nook VM running"
                    self.refreshStatus()
                    if !stopping {
                        self.restartCurrentTab()
                    }
                } else {
                    self.statusBanner = "VM action failed: \(res.stderr.trimmingCharacters(in: .whitespacesAndNewlines))"
                }
            }
        }
    }

    func restartCurrentTab() {
        restartToken[selectedTab, default: 0] += 1
    }

    func zoomIn() {
        fontSize = min(fontSize + 1.0, 32.0)
    }

    func zoomOut() {
        fontSize = max(fontSize - 1.0, 9.0)
    }

    func resetZoom() {
        fontSize = 13.0
    }

    func promptImport() {
        let panel = NSOpenPanel()
        panel.title = "Import into Nook (/home/node/repos)"
        panel.message = "Choose a file or folder on your Mac to copy into /home/node/repos/"
        panel.canChooseFiles = true
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.prompt = "Import to Nook"
        if panel.runModal() == .OK, let url = panel.url {
            importHostURL(url)
        }
    }

    func importHostURL(_ url: URL) {
        let name = url.lastPathComponent
        let guestDest = "/home/node/repos/\(name)"
        isBusy = true
        statusBanner = "Importing \(name) → \(guestDest)…"
        let bin = nookBinaryPath
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            let res = Self.runCommand(bin, args: ["import", url.path, guestDest])
            DispatchQueue.main.async {
                guard let self else { return }
                self.isBusy = false
                if res.exitCode == 0 {
                    self.statusBanner = "Imported \(name) into \(guestDest)"
                    self.refreshStatus()
                } else {
                    self.statusBanner = "Import failed: \(res.stderr.trimmingCharacters(in: .whitespacesAndNewlines))"
                }
            }
        }
    }

    func exportRepo(_ repoName: String) {
        let panel = NSSavePanel()
        panel.title = "Export /home/node/repos/\(repoName) to Mac"
        panel.nameFieldStringValue = repoName
        panel.prompt = "Export from Nook"
        if panel.runModal() == .OK, let destURL = panel.url {
            let guestSrc = "/home/node/repos/\(repoName)"
            isBusy = true
            statusBanner = "Exporting \(guestSrc) → \(destURL.path)…"
            let bin = nookBinaryPath
            DispatchQueue.global(qos: .userInitiated).async { [weak self] in
                let res = Self.runCommand(bin, args: ["export", guestSrc, destURL.path])
                DispatchQueue.main.async {
                    guard let self else { return }
                    self.isBusy = false
                    if res.exitCode == 0 {
                        self.statusBanner = "Exported \(repoName) to \(destURL.lastPathComponent)"
                    } else {
                        self.statusBanner = "Export failed: \(res.stderr.trimmingCharacters(in: .whitespacesAndNewlines))"
                    }
                }
            }
        }
    }

    private static func runCommand(_ executable: String, args: [String]) -> (exitCode: Int32, stdout: String, stderr: String) {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: executable)
        proc.arguments = args
        var env = ProcessInfo.processInfo.environment
        env["PATH"] = enrichedPATH()
        proc.environment = env

        let outPipe = Pipe()
        let errPipe = Pipe()
        proc.standardOutput = outPipe
        proc.standardError = errPipe

        do {
            try proc.run()
            proc.waitUntilExit()
        } catch {
            return (1, "", error.localizedDescription)
        }
        let outData = outPipe.fileHandleForReading.readDataToEndOfFile()
        let errData = errPipe.fileHandleForReading.readDataToEndOfFile()
        return (
            proc.terminationStatus,
            String(data: outData, encoding: .utf8) ?? "",
            String(data: errData, encoding: .utf8) ?? ""
        )
    }
}
