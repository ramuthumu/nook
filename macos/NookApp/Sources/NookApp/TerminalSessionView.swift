import AppKit
import SwiftTerm
import SwiftUI

final class NookTerminalContainerView: NSView, LocalProcessTerminalViewDelegate {
    let terminalView: LocalProcessTerminalView
    private let executablePath: String
    var arguments: [String]
    private var desiredRestartToken: Int = 0
    private var startedRestartToken: Int = -1
    private var hasLaidOut: Bool = false
    private var terminalUpdateScheduled = false
    private var terminalNeedsFocus = false
    private var currentFontSize: CGFloat = 13.0
    private var appliedTheme: NookTerminalTheme?
    private var pendingRestartAfterTermination: Bool = false
    private var terminateObserver: NSObjectProtocol?
    var onZoomIn: (() -> Void)?
    var onZoomOut: (() -> Void)?
    var onResetZoom: (() -> Void)?
    var isTabSelected: Bool = false {
        didSet {
            guard isTabSelected != oldValue else { return }
            isHidden = !isTabSelected
            if isTabSelected {
                scheduleTerminalUpdate(focus: true)
            }
        }
    }

    init(executablePath: String, arguments: [String]) {
        self.executablePath = executablePath
        self.arguments = arguments
        self.terminalView = LocalProcessTerminalView(frame: NSRect(x: 0, y: 0, width: 800, height: 500))
        super.init(frame: NSRect(x: 0, y: 0, width: 800, height: 500))
        setupTerminal()
        isHidden = true
        terminateObserver = NotificationCenter.default.addObserver(
            forName: NSApplication.willTerminateNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            guard let self else { return }
            if self.terminalView.process.running {
                self.terminalView.terminate()
            }
        }
    }

    deinit {
        if let terminateObserver {
            NotificationCenter.default.removeObserver(terminateObserver)
        }
        if terminalView.process.running {
            terminalView.terminate()
        }
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    private func setupTerminal() {
        wantsLayer = true
        terminalView.translatesAutoresizingMaskIntoConstraints = false
        terminalView.processDelegate = self
        terminalView.font = resolveFont(family: nil, size: currentFontSize)
        terminalView.optionAsMetaKey = true
        terminalView.linkHighlightMode = .hover
        terminalView.resolvesLinksAgainstShellDirectory = false
        applyTheme(.neutralDark)

        addSubview(terminalView)
        NSLayoutConstraint.activate([
            terminalView.leadingAnchor.constraint(equalTo: leadingAnchor),
            terminalView.trailingAnchor.constraint(equalTo: trailingAnchor),
            terminalView.topAnchor.constraint(equalTo: topAnchor),
            terminalView.bottomAnchor.constraint(equalTo: bottomAnchor)
        ])
    }

    private func resolveFont(family: String?, size: CGFloat) -> NSFont {
        if let family, !family.isEmpty {
            if let direct = NSFont(name: family, size: size) {
                return direct
            }
            if let managed = NSFontManager.shared.font(withFamily: family, traits: [], weight: 5, size: size) {
                return managed
            }
        }
        return NSFont(name: "Menlo-Regular", size: size) ?? NSFont.monospacedSystemFont(ofSize: size, weight: .regular)
    }

    func applyTheme(_ theme: NookTerminalTheme) {
        guard appliedTheme != theme else { return }
        let fontFamilyChanged = appliedTheme?.fontFamily != theme.fontFamily
        appliedTheme = theme

        let bg = theme.backgroundColor
        layer?.backgroundColor = bg.cgColor
        terminalView.nativeBackgroundColor = bg
        terminalView.nativeForegroundColor = theme.foregroundColor
        terminalView.caretColor = theme.cursorColor
        terminalView.caretTextColor = theme.cursorTextColor
        if let selBg = theme.selectionBackgroundColor {
            terminalView.selectedTextBackgroundColor = selBg
        }
        if let selFg = theme.selectionForegroundColor {
            terminalView.selectedTextForegroundColor = selFg
        }

        let ansiColors: [SwiftTerm.Color] = theme.paletteHex.compactMap { hex in
            guard let (r, g, b) = NookTerminalTheme.rgbComponents(fromHex: hex) else { return nil }
            return SwiftTerm.Color(red8: r, green8: g, blue8: b)
        }
        if ansiColors.count == 16 {
            terminalView.installColors(ansiColors)
        }

        if fontFamilyChanged {
            terminalView.font = resolveFont(family: theme.fontFamily, size: currentFontSize)
        }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        scheduleTerminalUpdate(focus: true)
    }

    override func layout() {
        super.layout()
        hasLaidOut = true
        scheduleTerminalUpdate()
    }

    func setRestartToken(_ token: Int) {
        guard token != desiredRestartToken else { return }
        desiredRestartToken = token
        scheduleTerminalUpdate()
    }

    private func scheduleTerminalUpdate(focus: Bool = false) {
        guard isTabSelected, window != nil else { return }
        terminalNeedsFocus = terminalNeedsFocus || focus
        guard !terminalUpdateScheduled,
              terminalNeedsFocus || desiredRestartToken != startedRestartToken else { return }
        terminalUpdateScheduled = true
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            self.terminalUpdateScheduled = false
            let shouldFocus = self.terminalNeedsFocus
            self.terminalNeedsFocus = false
            guard self.isTabSelected else { return }
            if shouldFocus {
                self.focusTerminal()
            }
            self.startIfReady()
        }
    }

    func setFontSize(_ size: CGFloat) {
        guard abs(currentFontSize - size) > 0.01 else { return }
        currentFontSize = size
        terminalView.font = resolveFont(family: appliedTheme?.fontFamily, size: size)
    }

    @objc func openSelectedWebLink(_ sender: Any?) {
        guard let selection = terminalView.getSelection() else {
            NSSound.beep()
            return
        }
        // Terminal applications can emit hard line breaks when drawing a URL.
        let text = selection.components(separatedBy: .newlines)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .joined()
        guard text.rangeOfCharacter(from: .whitespacesAndNewlines) == nil,
              let url = URL(string: text),
              let scheme = url.scheme?.lowercased(),
              scheme == "https" || scheme == "http",
              let host = url.host, !host.isEmpty else {
            NSSound.beep()
            return
        }
        NSWorkspace.shared.open(url)
    }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        guard isTabSelected, !isHidden else {
            return super.performKeyEquivalent(with: event)
        }
        let mods = event.modifierFlags.intersection(.deviceIndependentFlagsMask).subtracting([.numericPad, .function])
        if mods == .command || mods == [.command, .shift] {
            switch event.charactersIgnoringModifiers {
            case "c" where mods == .command && window?.firstResponder === terminalView:
                terminalView.copy(self)
                return true
            case "v" where mods == .command && window?.firstResponder === terminalView:
                terminalView.paste(self)
                return true
            case "+", "=":
                onZoomIn?()
                return true
            case "-", "_":
                if mods == .command {
                    onZoomOut?()
                    return true
                }
            case "0":
                if mods == .command {
                    onResetZoom?()
                    return true
                }
            default:
                break
            }
        }
        return super.performKeyEquivalent(with: event)
    }

    private func startIfReady() {
        guard isTabSelected,
              window != nil,
              hasLaidOut,
              bounds.width > 100,
              bounds.height > 100,
              desiredRestartToken != startedRestartToken else {
            return
        }
        if terminalView.process.running || terminalView.process.windingDown {
            if !pendingRestartAfterTermination {
                pendingRestartAfterTermination = true
                terminalView.terminate()
            }
            return
        }
        pendingRestartAfterTermination = false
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
        if pendingRestartAfterTermination {
            pendingRestartAfterTermination = false
            scheduleTerminalUpdate()
            return
        }
        let codeText = exitCode.map { " (exit code \($0))" } ?? ""
        source.feed(text: "\r\n\u{001B}[33m[Nook session ended\(codeText). Click ↻ in the toolbar to restart.]\u{001B}[0m\r\n")
    }
}

struct NookTerminalRepresentable: NSViewRepresentable {
    let executablePath: String
    let arguments: [String]
    let restartToken: Int
    let isSelected: Bool
    let mouseReporting: Bool
    let fontSize: CGFloat
    let theme: NookTerminalTheme
    let onZoomIn: () -> Void
    let onZoomOut: () -> Void
    let onResetZoom: () -> Void

    func makeNSView(context: Context) -> NookTerminalContainerView {
        let view = NookTerminalContainerView(executablePath: executablePath, arguments: arguments)
        view.terminalView.allowMouseReporting = mouseReporting
        view.onZoomIn = onZoomIn
        view.onZoomOut = onZoomOut
        view.onResetZoom = onResetZoom
        view.applyTheme(theme)
        view.setFontSize(fontSize)
        view.setRestartToken(restartToken)
        view.isTabSelected = isSelected
        return view
    }

    func updateNSView(_ nsView: NookTerminalContainerView, context: Context) {
        nsView.arguments = arguments
        if nsView.terminalView.allowMouseReporting != mouseReporting {
            nsView.terminalView.allowMouseReporting = mouseReporting
        }
        nsView.onZoomIn = onZoomIn
        nsView.onZoomOut = onZoomOut
        nsView.onResetZoom = onResetZoom
        nsView.applyTheme(theme)
        nsView.setFontSize(fontSize)
        nsView.setRestartToken(restartToken)
        nsView.isTabSelected = isSelected
    }
}
