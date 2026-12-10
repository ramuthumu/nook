import AppKit
import SwiftUI
import UniformTypeIdentifiers

struct NookMainView: View {
    @ObservedObject var vm: NookViewModel
    @AppStorage("nook.terminalMouseReporting") private var terminalMouseReporting = true
    @State private var openedTabs: Set<NookTab> = []
    @State private var isDropTargeted = false

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()
            ZStack {
                ForEach(NookTab.allCases.filter { openedTabs.contains($0) || vm.selectedTab == $0 }) { tab in
                    NookTerminalRepresentable(
                        executablePath: vm.nookBinaryPath,
                        arguments: vm.arguments(for: tab),
                        restartToken: vm.restartToken[tab, default: 0],
                        isSelected: vm.selectedTab == tab,
                        mouseReporting: terminalMouseReporting,
                        fontSize: vm.fontSize,
                        theme: vm.activeTheme,
                        onZoomIn: { vm.zoomIn() },
                        onZoomOut: { vm.zoomOut() },
                        onResetZoom: { vm.resetZoom() }
                    )
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .allowsHitTesting(vm.selectedTab == tab)
                    .accessibilityHidden(vm.selectedTab != tab)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            Divider()
            footerBar
        }
        .background(Color(nsColor: vm.activeTheme.backgroundColor))
        .onChange(of: vm.selectedTab, initial: true) { _, tab in
            openedTabs.insert(tab)
        }
        .onDrop(of: [.fileURL], isTargeted: $isDropTargeted) { providers in
            guard let first = providers.first else { return false }
            _ = first.loadObject(ofClass: URL.self) { url, _ in
                if let url {
                    DispatchQueue.main.async {
                        vm.importHostURL(url)
                    }
                }
            }
            return true
        }
        .overlay(
            RoundedRectangle(cornerRadius: 8)
                .stroke(isDropTargeted ? Color.accentColor : Color.clear, lineWidth: 3)
                .padding(4)
        )
        .sheet(isPresented: $vm.showExportSheet) {
            ExportRepoSheet(vm: vm)
        }
    }

    private var headerBar: some View {
        HStack(spacing: 14) {
            HStack(spacing: 8) {
                Circle()
                    .fill(statusColor)
                    .frame(width: 10, height: 10)
                Text(vm.vmState == "running" ? "VM Running" : "VM \(vm.vmState.capitalized)")
                    .font(.system(size: 12, weight: .semibold))
                Button(vm.vmState == "running" ? "Stop" : "Start") {
                    vm.toggleVMState()
                }
                .controlSize(.small)
                .disabled(vm.isBusy)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(Color.white.opacity(0.06))
            .clipShape(RoundedRectangle(cornerRadius: 7))

            HStack(spacing: 4) {
                ForEach(NookTab.allCases) { tab in
                    Button {
                        if vm.selectedTab != tab {
                            vm.selectedTab = tab
                        }
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: tab.icon)
                            Text(tab.title)
                        }
                        .font(.system(size: 12, weight: vm.selectedTab == tab ? .semibold : .regular))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .background(vm.selectedTab == tab ? Color.accentColor.opacity(0.25) : Color.clear)
                        .clipShape(RoundedRectangle(cornerRadius: 6))
                    }
                    .buttonStyle(.plain)
                }
                Button {
                    vm.restartCurrentTab()
                } label: {
                    Image(systemName: "arrow.clockwise")
                        .font(.system(size: 12, weight: .medium))
                        .padding(6)
                }
                .buttonStyle(.plain)
                .help("Restart current terminal tab")
            }
            .padding(3)
            .background(Color.white.opacity(0.05))
            .clipShape(RoundedRectangle(cornerRadius: 8))

            Spacer()

            HStack(spacing: 6) {
                Menu {
                    Toggle("Codex VM Network", isOn: Binding(
                        get: { vm.codexVMNetwork },
                        set: { enabled in
                            if enabled != vm.codexVMNetwork {
                                vm.toggleCodexVMNetwork()
                            }
                        }
                    ))
                } label: {
                    Label("Network Options", systemImage: networkIcon)
                        .labelStyle(.iconOnly)
                }
                .menuStyle(.borderlessButton)
                .fixedSize()
                .controlSize(.small)
                .disabled(vm.isBusy)
                .help("Network options. Changing Codex VM Network restarts the Codex tab.")
                Picker("Network", selection: Binding(
                    get: { vm.networkMode },
                    set: { vm.setNetworkMode($0) }
                )) {
                    ForEach(NookNetworkMode.allCases) { mode in
                        Text(mode.label).tag(mode)
                    }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 190)
                .disabled(vm.isBusy)
            }

            HStack(spacing: 6) {
                Menu {
                    themeMenuItems
                } label: {
                    Label("Theme", systemImage: "paintpalette")
                }
                .controlSize(.small)
                .help("Terminal color theme (Ghostty config & presets)")

                Button {
                    vm.promptImport()
                } label: {
                    Label("Import…", systemImage: "square.and.arrow.down")
                }
                .controlSize(.small)
                .disabled(vm.isBusy)
                .help("Copy a folder or file from Mac into /home/node/repos/")

                Button {
                    vm.refreshStatus()
                    vm.showExportSheet = true
                } label: {
                    Label("Export…", systemImage: "square.and.arrow.up")
                }
                .controlSize(.small)
                .disabled(vm.isBusy)
                .help("Copy a repository from /home/node/repos/ to your Mac")
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
        .background(Color(nsColor: vm.activeTheme.chromeBackgroundColor))
    }

    @ViewBuilder
    private var themeMenuItems: some View {
        Button {
            vm.selectTheme("auto")
        } label: {
            if vm.selectedThemeID == "auto" {
                Label("Auto (Ghostty Config)", systemImage: "checkmark")
            } else {
                Text("Auto (Ghostty Config)")
            }
        }
        Button {
            vm.reloadGhosttyConfig()
        } label: {
            Label("Reload Ghostty Config", systemImage: "arrow.clockwise")
        }
        Divider()
        ForEach([("neutral", "Neutral Dark"), ("ghostty-default", "Ghostty Default"), ("warm-charcoal", "Warm Charcoal")], id: \.0) { preset in
            Button {
                vm.selectTheme(preset.0)
            } label: {
                if vm.selectedThemeID == preset.0 {
                    Label(preset.1, systemImage: "checkmark")
                } else {
                    Text(preset.1)
                }
            }
        }
        if !vm.availableGhosttyThemes.isEmpty {
            Divider()
            Menu("Ghostty Themes") {
                ForEach(vm.availableGhosttyThemes, id: \.self) { name in
                    Button {
                        vm.selectTheme(name)
                    } label: {
                        if vm.selectedThemeID == name {
                            Label(name, systemImage: "checkmark")
                        } else {
                            Text(name)
                        }
                    }
                }
            }
        }
    }

    private var footerBar: some View {
        HStack {
            Image(systemName: "lock.shield")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
            Text(vm.statusBanner)
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
                .lineLimit(1)
            Spacer()
            Text("Drop files anywhere to import into ~/repos")
                .font(.system(size: 11))
                .foregroundStyle(.tertiary)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 5)
        .background(Color(nsColor: vm.activeTheme.chromeBackgroundColor))
    }

    private var statusColor: Color {
        switch vm.vmState {
        case "running": return .green
        case "stopped": return .orange
        default: return .gray
        }
    }

    private var networkIcon: String {
        switch vm.networkMode {
        case .lan: return "network.badge.shield.half.filled"
        case .lanPlus: return "globe"
        case .internet: return "shield.lefthalf.filled"
        }
    }
}

struct ExportRepoSheet: View {
    @ObservedObject var vm: NookViewModel
    @Environment(\.dismiss) private var dismiss
    @State private var customName: String = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Export from Nook (/home/node/repos)")
                .font(.headline)

            if vm.repos.isEmpty {
                Text("No top-level folders detected in /home/node/repos yet, or enter a relative path below:")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            } else {
                Text("Select a repository in /home/node/repos:")
                    .font(.subheadline)
                List(vm.repos, id: \.self) { repo in
                    HStack {
                        Image(systemName: "folder")
                        Text(repo)
                        Spacer()
                        Button("Export…") {
                            dismiss()
                            vm.exportRepo(repo)
                        }
                        .controlSize(.small)
                    }
                }
                .frame(height: 160)
            }

            HStack {
                TextField("Folder or file name under /home/node/repos/", text: $customName)
                    .textFieldStyle(.roundedBorder)
                Button("Export Custom…") {
                    let trimmed = customName.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !trimmed.isEmpty else { return }
                    dismiss()
                    vm.exportRepo(trimmed)
                }
                .disabled(customName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }

            HStack {
                Spacer()
                Button("Cancel") {
                    dismiss()
                }
            }
        }
        .padding(18)
        .frame(width: 440)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.regular)
        NSApp.activate(ignoringOtherApps: true)
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        true
    }
}

@main
struct NookDesktopApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var appDelegate
    @StateObject private var vm = NookViewModel()
    @AppStorage("nook.terminalMouseReporting") private var terminalMouseReporting = true

    var body: some Scene {
        WindowGroup("Nook — Isolated Agent Environment") {
            NookMainView(vm: vm)
                .frame(minWidth: 920, minHeight: 600)
                .preferredColorScheme(.dark)
        }
        .commands {
            CommandGroup(after: .toolbar) {
                Button("Zoom In") { vm.zoomIn() }
                    .keyboardShortcut("+", modifiers: .command)
                Button("Zoom In (Alt)") { vm.zoomIn() }
                    .keyboardShortcut("=", modifiers: .command)
                Button("Zoom Out") { vm.zoomOut() }
                    .keyboardShortcut("-", modifiers: .command)
                Button("Actual Size") { vm.resetZoom() }
                    .keyboardShortcut("0", modifiers: .command)
            }
            CommandMenu("Terminal") {
                Button("Open Selected Link") {
                    NSApp.sendAction(
                        #selector(NookTerminalContainerView.openSelectedWebLink(_:)), to: nil, from: nil
                    )
                }
                .keyboardShortcut("o", modifiers: [.command, .shift])
                Toggle("Send Mouse Events to Terminal Apps", isOn: $terminalMouseReporting)
                    .help("Turn off to drag and select text. Hold Shift while dragging to select with mouse reporting enabled.")
            }
            CommandMenu("Theme") {
                Button("Auto (Ghostty Config)") { vm.selectTheme("auto") }
                Button("Reload Ghostty Config") { vm.reloadGhosttyConfig() }
                Divider()
                Button("Neutral Dark") { vm.selectTheme("neutral") }
                Button("Ghostty Default") { vm.selectTheme("ghostty-default") }
                Button("Warm Charcoal") { vm.selectTheme("warm-charcoal") }
                if !vm.availableGhosttyThemes.isEmpty {
                    Divider()
                    Menu("Ghostty Themes") {
                        ForEach(vm.availableGhosttyThemes, id: \.self) { name in
                            Button(name) { vm.selectTheme(name) }
                        }
                    }
                }
            }
        }
    }
}
