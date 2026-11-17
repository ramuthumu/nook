import AppKit
import SwiftUI
import UniformTypeIdentifiers

struct NookMainView: View {
    @ObservedObject var vm: NookViewModel
    @State private var isDropTargeted = false

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()
            ZStack {
                ForEach(NookTab.allCases) { tab in
                    NookTerminalRepresentable(
                        executablePath: vm.nookBinaryPath,
                        arguments: [tab.rawValue],
                        restartToken: vm.restartToken[tab, default: 0],
                        isSelected: vm.selectedTab == tab,
                        fontSize: vm.fontSize,
                        onZoomIn: { vm.zoomIn() },
                        onZoomOut: { vm.zoomOut() },
                        onResetZoom: { vm.resetZoom() }
                    )
                    .opacity(vm.selectedTab == tab ? 1.0 : 0.0)
                    .allowsHitTesting(vm.selectedTab == tab)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            Divider()
            footerBar
        }
        .background(Color(nsColor: NSColor(calibratedRed: 0.08, green: 0.09, blue: 0.11, alpha: 1.0)))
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
                        vm.selectedTab = tab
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
                Image(systemName: networkIcon)
                    .foregroundStyle(.secondary)
                    .font(.system(size: 12))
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
        .background(Color(nsColor: NSColor(calibratedRed: 0.11, green: 0.12, blue: 0.15, alpha: 1.0)))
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
        .background(Color(nsColor: NSColor(calibratedRed: 0.10, green: 0.11, blue: 0.14, alpha: 1.0)))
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
        }
    }
}
