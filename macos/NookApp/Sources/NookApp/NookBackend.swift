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
    case pi = "pi"
    case shell = "shell"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .codex: return "Codex"
        case .agy: return "Antigravity"
        case .pi: return "Pi"
        case .shell: return "Shell"
        }
    }

    var icon: String {
        switch self {
        case .codex: return "sparkles"
        case .agy: return "bolt.horizontal.circle"
        case .pi: return "chevron.left.forwardslash.chevron.right"
        case .shell: return "terminal"
        }
    }
}

struct NookTerminalTheme: Equatable {
    let id: String
    let name: String
    var backgroundHex: String
    var foregroundHex: String
    var cursorHex: String
    var cursorTextHex: String?
    var selectionBackgroundHex: String?
    var selectionForegroundHex: String?
    var paletteHex: [String]
    var fontFamily: String?

    var backgroundColor: NSColor {
        Self.nsColor(fromHex: backgroundHex) ?? NSColor(srgbRed: 0.12, green: 0.12, blue: 0.12, alpha: 1.0)
    }

    var foregroundColor: NSColor {
        Self.nsColor(fromHex: foregroundHex) ?? NSColor(srgbRed: 0.90, green: 0.90, blue: 0.90, alpha: 1.0)
    }

    var cursorColor: NSColor {
        Self.nsColor(fromHex: cursorHex) ?? foregroundColor
    }

    var cursorTextColor: NSColor? {
        cursorTextHex.flatMap { Self.nsColor(fromHex: $0) }
    }

    var selectionBackgroundColor: NSColor? {
        selectionBackgroundHex.flatMap { Self.nsColor(fromHex: $0) }
    }

    var selectionForegroundColor: NSColor? {
        selectionForegroundHex.flatMap { Self.nsColor(fromHex: $0) }
    }

    var chromeBackgroundColor: NSColor {
        let base = backgroundColor.usingColorSpace(.sRGB) ?? backgroundColor
        var r: CGFloat = 0, g: CGFloat = 0, b: CGFloat = 0, a: CGFloat = 1
        base.getRed(&r, green: &g, blue: &b, alpha: &a)
        let lum = 0.2126 * r + 0.7152 * g + 0.0722 * b
        let delta: CGFloat = lum < 0.5 ? 0.035 : -0.045
        return NSColor(
            srgbRed: min(max(r + delta, 0.0), 1.0),
            green: min(max(g + delta, 0.0), 1.0),
            blue: min(max(b + delta, 0.0), 1.0),
            alpha: 1.0
        )
    }

    static let ghosttyPaletteHex: [String] = [
        "#1d1f21", "#cc6666", "#b5bd68", "#f0c674",
        "#81a2be", "#b294bb", "#8abeb7", "#c5c8c6",
        "#666666", "#d54e53", "#b9ca4a", "#e7c547",
        "#7aa6da", "#c397d8", "#70c0b1", "#eaeaea"
    ]

    static let neutralDark = NookTerminalTheme(
        id: "neutral",
        name: "Neutral Dark",
        backgroundHex: "#1e1e1e",
        foregroundHex: "#e6e6e6",
        cursorHex: "#e6e6e6",
        cursorTextHex: "#1e1e1e",
        selectionBackgroundHex: "#3a3d41",
        selectionForegroundHex: "#ffffff",
        paletteHex: ghosttyPaletteHex,
        fontFamily: nil
    )

    static let ghosttyDefault = NookTerminalTheme(
        id: "ghostty-default",
        name: "Ghostty Default",
        backgroundHex: "#282c34",
        foregroundHex: "#ffffff",
        cursorHex: "#ffffff",
        cursorTextHex: "#282c34",
        selectionBackgroundHex: "#3e4451",
        selectionForegroundHex: "#ffffff",
        paletteHex: ghosttyPaletteHex,
        fontFamily: nil
    )

    static let warmCharcoal = NookTerminalTheme(
        id: "warm-charcoal",
        name: "Warm Charcoal",
        backgroundHex: "#181818",
        foregroundHex: "#e4e4e4",
        cursorHex: "#e4e4e4",
        cursorTextHex: "#181818",
        selectionBackgroundHex: "#363636",
        selectionForegroundHex: "#ffffff",
        paletteHex: ghosttyPaletteHex,
        fontFamily: nil
    )

    static func normalizeHex(_ raw: String) -> String? {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.hasPrefix("#") {
            s.removeFirst()
        }
        guard s.count == 6, UInt32(s, radix: 16) != nil else {
            return nil
        }
        return "#" + s.lowercased()
    }

    static func rgbComponents(fromHex raw: String) -> (UInt16, UInt16, UInt16)? {
        guard let normalized = normalizeHex(raw) else { return nil }
        let hex = String(normalized.dropFirst())
        guard let value = UInt32(hex, radix: 16) else { return nil }
        let r = UInt16((value >> 16) & 0xFF)
        let g = UInt16((value >> 8) & 0xFF)
        let b = UInt16(value & 0xFF)
        return (r, g, b)
    }

    static func nsColor(fromHex raw: String) -> NSColor? {
        guard let (r, g, b) = rgbComponents(fromHex: raw) else { return nil }
        return NSColor(
            srgbRed: CGFloat(r) / 255.0,
            green: CGFloat(g) / 255.0,
            blue: CGFloat(b) / 255.0,
            alpha: 1.0
        )
    }
}

enum GhosttyThemeLoader {
    private static var homeDir: String {
        FileManager.default.homeDirectoryForCurrentUser.path
    }

    static func configPaths() -> [String] {
        [
            "\(homeDir)/.config/ghostty/config",
            "\(homeDir)/Library/Application Support/com.mitchellh.ghostty/config"
        ]
    }

    static func themeDirectories() -> [String] {
        [
            "\(homeDir)/.config/ghostty/themes",
            "\(homeDir)/Library/Application Support/com.mitchellh.ghostty/themes",
            "/Applications/Ghostty.app/Contents/Resources/ghostty/themes",
            "\(homeDir)/Applications/Ghostty.app/Contents/Resources/ghostty/themes"
        ]
    }

    static func discoverThemes() -> [String] {
        var names = Set<String>()
        let fm = FileManager.default
        for dir in themeDirectories() {
            guard let items = try? fm.contentsOfDirectory(atPath: dir) else { continue }
            for item in items where !item.hasPrefix(".") {
                var isDir: ObjCBool = false
                let full = (dir as NSString).appendingPathComponent(item)
                if fm.fileExists(atPath: full, isDirectory: &isDir), !isDir.boolValue {
                    names.insert(item)
                }
            }
        }
        return names.sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
    }

    static func loadTheme(selectionID: String) -> (theme: NookTerminalTheme, fontSize: CGFloat?) {
        switch selectionID {
        case "neutral":
            return (NookTerminalTheme.neutralDark, nil)
        case "ghostty-default":
            return (NookTerminalTheme.ghosttyDefault, nil)
        case "warm-charcoal":
            return (NookTerminalTheme.warmCharcoal, nil)
        case "auto":
            return loadFromGhosttyConfig()
        default:
            if let named = loadNamedThemeFile(named: selectionID, base: NookTerminalTheme.ghosttyDefault) {
                return (named, nil)
            }
            return (NookTerminalTheme.neutralDark, nil)
        }
    }

    private struct ParsedGhosttyEntries {
        var themeSpec: String?
        var fontFamily: String?
        var fontSize: CGFloat?
        var colorOverrides: [(String, String)] = []
    }

    private static func parseConfigText(_ text: String) -> ParsedGhosttyEntries {
        var parsed = ParsedGhosttyEntries()
        for rawLine in text.split(whereSeparator: \.isNewline) {
            let trimmed = rawLine.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty || trimmed.hasPrefix("#") {
                continue
            }
            let parts = trimmed.split(separator: "=", maxSplits: 1)
            guard parts.count == 2 else { continue }
            let key = parts[0].trimmingCharacters(in: .whitespaces)
            var value = parts[1].trimmingCharacters(in: .whitespaces)
            if (value.hasPrefix("\"") && value.hasSuffix("\"") && value.count >= 2) ||
               (value.hasPrefix("'") && value.hasSuffix("'") && value.count >= 2) {
                value = String(value.dropFirst().dropLast())
            }
            switch key {
            case "theme":
                parsed.themeSpec = value
            case "font-family":
                if !value.isEmpty {
                    parsed.fontFamily = value
                }
            case "font-size":
                if let size = Double(value), size >= 9, size <= 32 {
                    parsed.fontSize = CGFloat(size)
                }
            case "background", "foreground", "cursor-color", "cursor-text",
                 "selection-background", "selection-foreground", "palette":
                parsed.colorOverrides.append((key, value))
            default:
                break
            }
        }
        return parsed
    }

    private static func applyColorOverrides(_ overrides: [(String, String)], to theme: inout NookTerminalTheme) {
        for (key, value) in overrides {
            switch key {
            case "background":
                if let hex = NookTerminalTheme.normalizeHex(value) { theme.backgroundHex = hex }
            case "foreground":
                if let hex = NookTerminalTheme.normalizeHex(value) { theme.foregroundHex = hex }
            case "cursor-color":
                if let hex = NookTerminalTheme.normalizeHex(value) { theme.cursorHex = hex }
            case "cursor-text":
                if let hex = NookTerminalTheme.normalizeHex(value) { theme.cursorTextHex = hex }
            case "selection-background":
                if let hex = NookTerminalTheme.normalizeHex(value) { theme.selectionBackgroundHex = hex }
            case "selection-foreground":
                if let hex = NookTerminalTheme.normalizeHex(value) { theme.selectionForegroundHex = hex }
            case "palette":
                let parts = value.split(separator: "=", maxSplits: 1)
                if parts.count == 2,
                   let idx = Int(parts[0].trimmingCharacters(in: .whitespaces)),
                   idx >= 0, idx < 16,
                   let hex = NookTerminalTheme.normalizeHex(String(parts[1])) {
                    if theme.paletteHex.count < 16 {
                        theme.paletteHex = NookTerminalTheme.ghosttyPaletteHex
                    }
                    theme.paletteHex[idx] = hex
                }
            default:
                break
            }
        }
    }

    private static func resolveThemeName(fromSpec spec: String) -> String? {
        let trimmed = spec.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        if !trimmed.contains(",") && !trimmed.contains("dark:") && !trimmed.contains("light:") {
            return trimmed
        }
        var darkName: String?
        var lightName: String?
        for entry in trimmed.split(separator: ",") {
            let pair = entry.split(separator: ":", maxSplits: 1)
            guard pair.count == 2 else { continue }
            let mode = pair[0].trimmingCharacters(in: .whitespaces)
            let name = pair[1].trimmingCharacters(in: .whitespaces)
            if mode == "dark" { darkName = name }
            if mode == "light" { lightName = name }
        }
        return darkName ?? lightName
    }

    private static func loadNamedThemeFile(named name: String, base: NookTerminalTheme) -> NookTerminalTheme? {
        for dir in themeDirectories() {
            let path = (dir as NSString).appendingPathComponent(name)
            guard let text = try? String(contentsOfFile: path, encoding: .utf8) else { continue }
            let parsed = parseConfigText(text)
            var theme = NookTerminalTheme(
                id: name,
                name: name,
                backgroundHex: base.backgroundHex,
                foregroundHex: base.foregroundHex,
                cursorHex: base.cursorHex,
                cursorTextHex: base.cursorTextHex,
                selectionBackgroundHex: base.selectionBackgroundHex,
                selectionForegroundHex: base.selectionForegroundHex,
                paletteHex: base.paletteHex,
                fontFamily: base.fontFamily
            )
            applyColorOverrides(parsed.colorOverrides, to: &theme)
            return theme
        }
        return nil
    }

    private static func loadFromGhosttyConfig() -> (theme: NookTerminalTheme, fontSize: CGFloat?) {
        var combined = ParsedGhosttyEntries()
        var foundConfig = false
        for path in configPaths() {
            guard let text = try? String(contentsOfFile: path, encoding: .utf8) else { continue }
            foundConfig = true
            let parsed = parseConfigText(text)
            if let t = parsed.themeSpec { combined.themeSpec = t }
            if let f = parsed.fontFamily { combined.fontFamily = f }
            if let s = parsed.fontSize { combined.fontSize = s }
            combined.colorOverrides.append(contentsOf: parsed.colorOverrides)
        }

        let hasColorConfig = combined.themeSpec != nil || !combined.colorOverrides.isEmpty
        var theme = (foundConfig && hasColorConfig) ? NookTerminalTheme.ghosttyDefault : NookTerminalTheme.neutralDark

        if let spec = combined.themeSpec,
           let resolvedName = resolveThemeName(fromSpec: spec),
           let loaded = loadNamedThemeFile(named: resolvedName, base: NookTerminalTheme.ghosttyDefault) {
            theme = loaded
        }
        applyColorOverrides(combined.colorOverrides, to: &theme)
        if let fontFamily = combined.fontFamily {
            theme.fontFamily = fontFamily
        }
        return (theme, combined.fontSize)
    }
}

final class NookViewModel: ObservableObject {
    @Published var vmState: String = "checking"
    @Published var networkMode: NookNetworkMode = .lan
    @Published var repos: [String] = []
    @Published var isBusy: Bool = false
    @Published var statusBanner: String = "No host folders or SSH agent shared"
    @Published var selectedTab: NookTab = .codex
    @Published var restartToken: [NookTab: Int] = [:]
    @Published var showExportSheet: Bool = false
    @Published var fontSize: CGFloat = 13.0
    @Published var selectedThemeID: String
    @Published var activeTheme: NookTerminalTheme
    @Published var availableGhosttyThemes: [String] = []
    @Published var codexVMNetwork: Bool

    let nookBinaryPath: String
    private var timer: Timer?
    private var pendingResetTabs: Set<NookTab> = []

    init() {
        let savedThemeID = UserDefaults.standard.string(forKey: "nook.theme") ?? "auto"
        self.selectedThemeID = savedThemeID
        self.codexVMNetwork = UserDefaults.standard.object(forKey: "nook.codexVMNetwork") as? Bool ?? true
        let initial = GhosttyThemeLoader.loadTheme(selectionID: savedThemeID)
        self.activeTheme = initial.theme
        if let ghosttyFontSize = initial.fontSize {
            self.fontSize = ghosttyFontSize
        }
        self.availableGhosttyThemes = GhosttyThemeLoader.discoverThemes()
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
        pendingResetTabs.insert(selectedTab)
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

    func selectTheme(_ id: String) {
        selectedThemeID = id
        UserDefaults.standard.set(id, forKey: "nook.theme")
        let loaded = GhosttyThemeLoader.loadTheme(selectionID: id)
        activeTheme = loaded.theme
        if id == "auto", let ghosttyFontSize = loaded.fontSize {
            fontSize = ghosttyFontSize
        }
        availableGhosttyThemes = GhosttyThemeLoader.discoverThemes()
        statusBanner = "Theme: \(loaded.theme.name)"
    }

    func reloadGhosttyConfig() {
        selectTheme("auto")
    }

    func arguments(for tab: NookTab) -> [String] {
        var args = [tab.rawValue]
        if pendingResetTabs.contains(tab) || restartToken[tab, default: 0] > 0 {
            args.append("--reset")
        }
        if tab == .codex && codexVMNetwork {
            args.append("--vm-network")
        }
        return args
    }

    func toggleCodexVMNetwork() {
        codexVMNetwork.toggle()
        UserDefaults.standard.set(codexVMNetwork, forKey: "nook.codexVMNetwork")
        statusBanner = codexVMNetwork
            ? "Codex VM network enabled (restarting Codex tab)"
            : "Codex VM network disabled (restarting Codex tab)"
        pendingResetTabs.insert(.codex)
        restartToken[.codex, default: 0] += 1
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
