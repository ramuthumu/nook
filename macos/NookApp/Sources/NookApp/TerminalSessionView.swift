import AppKit
import SwiftTerm
import SwiftUI

final class NookTerminalContainerView: NSView, LocalProcessTerminalViewDelegate {
    let terminalView: LocalProcessTerminalView
    private let executablePath: String
    private let arguments: [String]
    private var desiredRestartToken: Int = 0
    private var startedRestartToken: Int = -1
    private var metalConfigured: Bool = false
    var isTabSelected: Bool = false {
        didSet {
            isHidden = !isTabSelected
            if isTabSelected {
                startIfReady()
                focusTerminal()
            }
        }
    }

    init(executablePath: String, arguments: [String]) {
        self.executablePath = executablePath
        self.arguments = arguments
        self.terminalView = LocalProcessTerminalView(frame: NSRect(x: 0, y: 0, width: 800, height: 500))
        super.init(frame: NSRect(x: 0, y: 0, width: 800, height: 500))
        setupTerminal()
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    private func setupTerminal() {
        wantsLayer = true
        let bg = NSColor(calibratedRed: 0.08, green: 0.09, blue: 0.11, alpha: 1.0)
        layer?.backgroundColor = bg.cgColor

        terminalView.translatesAutoresizingMaskIntoConstraints = false
        terminalView.processDelegate = self
        if let menlo = NSFont(name: "Menlo-Regular", size: 13) {
            terminalView.font = menlo
        } else {
            terminalView.font = NSFont.monospacedSystemFont(ofSize: 13, weight: .regular)
        }
        terminalView.nativeBackgroundColor = bg
        terminalView.nativeForegroundColor = NSColor(calibratedRed: 0.91, green: 0.93, blue: 0.96, alpha: 1.0)
        terminalView.caretColor = NSColor(calibratedRed: 0.45, green: 0.72, blue: 1.0, alpha: 1.0)
        terminalView.optionAsMetaKey = true

        addSubview(terminalView)
        NSLayoutConstraint.activate([
            terminalView.leadingAnchor.constraint(equalTo: leadingAnchor),
            terminalView.trailingAnchor.constraint(equalTo: trailingAnchor),
            terminalView.topAnchor.constraint(equalTo: topAnchor),
            terminalView.bottomAnchor.constraint(equalTo: bottomAnchor)
        ])
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if window != nil && !metalConfigured {
            metalConfigured = true
            try? terminalView.setUseMetal(true)
        }
        startIfReady()
    }

    override func layout() {
        super.layout()
        startIfReady()
    }

    func setRestartToken(_ token: Int) {
        desiredRestartToken = token
        startIfReady()
    }

    private func startIfReady() {
        guard isTabSelected,
              window != nil,
              bounds.width > 100,
              bounds.height > 100,
              desiredRestartToken != startedRestartToken else {
            return
        }
        startedRestartToken = desiredRestartToken
        let env = [
            "TERM=xterm-256color",
            "COLORTERM=truecolor",
            "LANG=C.UTF-8",
            "LC_ALL=C.UTF-8",
            "HOME=\(FileManager.default.homeDirectoryForCurrentUser.path)",
            "PATH=\(NookViewModel.enrichedPATH())"
        ]
        terminalView.startProcess(
            executable: executablePath,
            args: arguments,
            environment: env,
            execName: "nook"
        )
    }

    func focusTerminal() {
        guard isTabSelected, let window else { return }
        if window.firstResponder !== terminalView {
            window.makeFirstResponder(terminalView)
        }
    }

    func sizeChanged(source: LocalProcessTerminalView, newCols: Int, newRows: Int) {}

    func setTerminalTitle(source: LocalProcessTerminalView, title: String) {}

    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}

    func processTerminated(source: TerminalView, exitCode: Int32?) {
        let codeText = exitCode.map { " (exit code \($0))" } ?? ""
        source.feed(text: "\r\n\u{001B}[33m[Nook session ended\(codeText). Click ↻ in the toolbar to restart.]\u{001B}[0m\r\n")
    }
}

struct NookTerminalRepresentable: NSViewRepresentable {
    let executablePath: String
    let arguments: [String]
    let restartToken: Int
    let isSelected: Bool

    func makeNSView(context: Context) -> NookTerminalContainerView {
        let view = NookTerminalContainerView(executablePath: executablePath, arguments: arguments)
        view.setRestartToken(restartToken)
        view.isTabSelected = isSelected
        return view
    }

    func updateNSView(_ nsView: NookTerminalContainerView, context: Context) {
        nsView.setRestartToken(restartToken)
        nsView.isTabSelected = isSelected
    }
}
