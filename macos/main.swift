import AppKit
import Foundation
import WebKit

struct RuntimeInfo: Decodable {
    let service: String?
    let addr: String?
    let port: Int?
    let pid: Int?
}

struct OverviewTelemetry: Decodable {
    struct TodayInfo: Decodable {
        let saved_cny: Double?
        let requests: Int?
    }
    struct TierInfo: Decodable {
        let tier: String
        let healthy: Int
        let enabled: Int
    }
    let today: TodayInfo?
    let tiers: [TierInfo]?
    let provider_count: Int?
}

struct AutoStartInfo: Decodable {
    let enabled: Bool
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate, WKUIDelegate {
    private var window: NSWindow!
    private var webView: WKWebView!
    private var splashView: NSView!
    private var statusItem: NSStatusItem!
    private var statusInfoItem: NSMenuItem!
    private var autoStartItem: NSMenuItem!

    private var daemonProcess: Process?
    private var telemetryTask: Task<Void, Never>?
    private var activeBaseURL: URL = URL(string: "http://127.0.0.1:8790")!
    private var autoStartEnabled = false
    private var isQuitting = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.regular)
        setupMainMenu()
        setupStatusBar()
        setupWindow()
        showWindow()

        Task {
            await ensureDaemonAndLoad()
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        showWindow()
        return true
    }

    func applicationWillTerminate(_ notification: Notification) {
        telemetryTask?.cancel()
        stopOwnedDaemon()
    }

    // Closing the window hides it while keeping llm-hubd running in the background.
    func windowShouldClose(_ sender: NSWindow) -> Bool {
        if isQuitting {
            return true
        }
        sender.orderOut(nil)
        return false
    }

    // MARK: - Window & Native Splash

    private func setupWindow() {
        let frame = NSRect(x: 0, y: 0, width: 1240, height: 820)
        window = NSWindow(
            contentRect: frame,
            styleMask: [.titled, .closable, .miniaturizable, .resizable],
            backing: .buffered,
            defer: false
        )
        window.title = "LLM Hub · 本地大模型免费额度网关"
        window.minSize = NSSize(width: 960, height: 640)
        window.center()
        window.delegate = self
        window.isReleasedWhenClosed = false
        window.toolbarStyle = .unified

        let root = NSView(frame: frame)
        root.autoresizingMask = [.width, .height]
        window.contentView = root

        let config = WKWebViewConfiguration()
        config.websiteDataStore = .default()
        webView = WKWebView(frame: root.bounds, configuration: config)
        webView.autoresizingMask = [.width, .height]
        webView.navigationDelegate = self
        webView.uiDelegate = self
        webView.setValue(false, forKey: "drawsBackground")
        root.addSubview(webView)

        // Instant native coin splash before WKWebView connects
        splashView = buildNativeSplashView(frame: root.bounds)
        root.addSubview(splashView)
    }

    private func buildNativeSplashView(frame: NSRect) -> NSView {
        let overlay = NSView(frame: frame)
        overlay.autoresizingMask = [.width, .height]
        overlay.wantsLayer = true
        overlay.layer?.backgroundColor = NSColor(calibratedRed: 0.97, green: 0.955, blue: 0.92, alpha: 1.0).cgColor

        let stack = NSStackView()
        stack.orientation = .vertical
        stack.alignment = .centerX
        stack.spacing = 12
        stack.translatesAutoresizingMaskIntoConstraints = false

        let coinBadge = NSImageView()
        coinBadge.imageScaling = .scaleProportionallyUpOrDown
        coinBadge.translatesAutoresizingMaskIntoConstraints = false
        coinBadge.widthAnchor.constraint(equalToConstant: 104).isActive = true
        coinBadge.heightAnchor.constraint(equalToConstant: 104).isActive = true
        if let appIcon = NSApp.applicationIconImage {
            coinBadge.image = appIcon
        }
        coinBadge.wantsLayer = true
        let bob = CABasicAnimation(keyPath: "transform.translation.y")
        bob.fromValue = 0
        bob.toValue = 10
        bob.duration = 0.55
        bob.autoreverses = true
        bob.repeatCount = .infinity
        bob.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        coinBadge.layer?.add(bob, forKey: "coinBob")

        let title = NSTextField(labelWithString: "LLM Hub · Arcade Console")
        title.font = NSFont.systemFont(ofSize: 22, weight: .heavy)
        title.textColor = NSColor(calibratedRed: 0.78, green: 0.45, blue: 0.03, alpha: 1.0)

        let subtitle = NSTextField(labelWithString: "正在热身省钱管道… 启动本地免单网关")
        subtitle.font = NSFont.systemFont(ofSize: 14, weight: .semibold)
        subtitle.textColor = NSColor(calibratedRed: 0.34, green: 0.27, blue: 0.18, alpha: 1.0)

        stack.addArrangedSubview(coinBadge)
        stack.addArrangedSubview(title)
        stack.addArrangedSubview(subtitle)
        overlay.addSubview(stack)

        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: overlay.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: overlay.centerYAnchor)
        ])
        return overlay
    }

    private func hideNativeSplash() {
        guard !splashView.isHidden else { return }
        NSAnimationContext.runAnimationGroup({ ctx in
            ctx.duration = 0.28
            splashView.animator().alphaValue = 0
        }, completionHandler: {
            Task { @MainActor in
                self.splashView.isHidden = true
            }
        })
    }

    @objc private func showWindow() {
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    // MARK: - Menu Bar & App Menu

    private func setupStatusBar() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        if let btn = statusItem.button {
            btn.title = "¥ Hub"
            btn.font = NSFont.monospacedDigitSystemFont(ofSize: 12, weight: .bold)
            btn.toolTip = "LLM Hub 本地免费额度网关"
        }

        let menu = NSMenu()
        statusInfoItem = NSMenuItem(title: "网关状态：启动中…", action: nil, keyEquivalent: "")
        statusInfoItem.isEnabled = false
        menu.addItem(statusInfoItem)
        menu.addItem(NSMenuItem.separator())

        let openItem = NSMenuItem(title: "打开控制台", action: #selector(showWindow), keyEquivalent: "")
        openItem.target = self
        menu.addItem(openItem)

        let radarItem = NSMenuItem(title: "刷新免费雷达", action: #selector(triggerRadarRefresh), keyEquivalent: "")
        radarItem.target = self
        menu.addItem(radarItem)

        let browserItem = NSMenuItem(title: "在浏览器中打开", action: #selector(openInBrowser), keyEquivalent: "")
        browserItem.target = self
        menu.addItem(browserItem)

        let restartItem = NSMenuItem(title: "重启网关", action: #selector(restartDaemon), keyEquivalent: "")
        restartItem.target = self
        menu.addItem(restartItem)

        autoStartItem = NSMenuItem(title: "开机自动启动", action: #selector(toggleAutoStart), keyEquivalent: "")
        autoStartItem.target = self
        autoStartItem.state = .off
        menu.addItem(autoStartItem)

        menu.addItem(NSMenuItem.separator())

        let quitItem = NSMenuItem(title: "退出 LLM Hub", action: #selector(quitApp), keyEquivalent: "q")
        quitItem.target = self
        menu.addItem(quitItem)

        statusItem.menu = menu
    }

    private func setupMainMenu() {
        let mainMenu = NSMenu()

        // App menu
        let appMenuItem = NSMenuItem()
        let appMenu = NSMenu()
        let quitItem = NSMenuItem(title: "退出 LLM Hub", action: #selector(quitApp), keyEquivalent: "q")
        quitItem.target = self
        appMenu.addItem(quitItem)
        appMenuItem.submenu = appMenu
        mainMenu.addItem(appMenuItem)

        // Edit menu (essential for Cmd+C / Cmd+V / Cmd+A inside WKWebView!)
        let editMenuItem = NSMenuItem()
        let editMenu = NSMenu(title: "编辑")
        editMenu.addItem(withTitle: "撤销", action: Selector(("undo:")), keyEquivalent: "z")
        editMenu.addItem(withTitle: "重做", action: Selector(("redo:")), keyEquivalent: "Z")
        editMenu.addItem(NSMenuItem.separator())
        editMenu.addItem(withTitle: "剪切", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        editMenu.addItem(withTitle: "拷贝", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        editMenu.addItem(withTitle: "粘贴", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        editMenu.addItem(withTitle: "全选", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        editMenuItem.submenu = editMenu
        mainMenu.addItem(editMenuItem)

        // View menu
        let viewMenuItem = NSMenuItem()
        let viewMenu = NSMenu(title: "视图")
        let reloadItem = NSMenuItem(title: "刷新页面", action: #selector(reloadWebView), keyEquivalent: "r")
        reloadItem.target = self
        viewMenu.addItem(reloadItem)
        viewMenuItem.submenu = viewMenu
        mainMenu.addItem(viewMenuItem)

        NSApp.mainMenu = mainMenu
    }

    @objc private func triggerRadarRefresh() {
        showWindow()
        webView.evaluateJavaScript("window.__llmHubRefreshRadar && window.__llmHubRefreshRadar();", completionHandler: nil)
    }

    @objc private func openInBrowser() {
        NSWorkspace.shared.open(activeBaseURL)
    }

    @objc private func reloadWebView() {
        webView.reload()
    }

    @objc private func restartDaemon() {
        statusInfoItem.title = "网关状态：正在重启…"
        stopOwnedDaemon()
        Task {
            try? await Task.sleep(nanoseconds: 350_000_000)
            await ensureDaemonAndLoad(forceSpawn: true)
        }
    }

    @objc private func toggleAutoStart() {
        let next = !autoStartEnabled
        Task {
            let url = activeBaseURL.appendingPathComponent("api/system/autostart")
            var req = URLRequest(url: url)
            req.httpMethod = "POST"
            req.timeoutInterval = 3.0
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = "{\"enabled\":\(next ? "true" : "false")}".data(using: .utf8)
            if let (data, resp) = try? await URLSession.shared.data(for: req),
               let http = resp as? HTTPURLResponse, http.statusCode == 200,
               let info = try? JSONDecoder().decode(AutoStartInfo.self, from: data) {
                autoStartEnabled = info.enabled
                autoStartItem.state = info.enabled ? .on : .off
            }
        }
    }

    private func startTelemetryLoop() {
        telemetryTask?.cancel()
        telemetryTask = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                await self.refreshMenuBarTelemetry()
                try? await Task.sleep(nanoseconds: 10_000_000_000)
            }
        }
    }

    private func refreshMenuBarTelemetry() async {
        // 1. Fetch /api/overview for live savings & online tier counts
        let ovURL = activeBaseURL.appendingPathComponent("api/overview")
        var ovReq = URLRequest(url: ovURL)
        ovReq.timeoutInterval = 2.0
        do {
            let (data, resp) = try await URLSession.shared.data(for: ovReq)
            guard let http = resp as? HTTPURLResponse, http.statusCode == 200,
                  let ov = try? JSONDecoder().decode(OverviewTelemetry.self, from: data) else {
                statusItem.button?.title = "¥ Hub"
                return
            }
            let saved = ov.today?.saved_cny ?? 0
            let tiers = ov.tiers ?? []
            var t1 = 0, t2 = 0, t3 = 0
            for t in tiers {
                switch t.tier {
                case "t1": t1 = t.healthy
                case "t2": t2 = t.healthy
                case "t3": t3 = t.healthy
                default: break
                }
            }
            let totalHealthy = t1 + t2 + t3
            let hostPort = activeBaseURL.host.map { h in activeBaseURL.port.map { "\(h):\($0)" } ?? h } ?? activeBaseURL.absoluteString

            if totalHealthy > 0 || saved > 0 {
                statusItem.button?.title = String(format: "¥%.2f · %d在线", saved, totalHealthy)
                statusItem.button?.toolTip = String(format: "LLM Hub · 今日已省 ¥%.2f · T1:%d T2:%d T3:%d", saved, t1, t2, t3)
                statusInfoItem.title = String(format: "运行中 · %@ · T1:%d T2:%d T3:%d", hostPort, t1, t2, t3)
            } else {
                statusItem.button?.title = "¥ Hub"
                statusItem.button?.toolTip = "LLM Hub 本地免费额度网关（暂无在线节点）"
                statusInfoItem.title = "运行中 · \(hostPort) · 待导入节点"
            }
        } catch {
            statusItem.button?.title = "¥ Hub"
        }

        // 2. Sync LaunchAgent autostart checkmark
        let asURL = activeBaseURL.appendingPathComponent("api/system/autostart")
        var asReq = URLRequest(url: asURL)
        asReq.timeoutInterval = 1.5
        if let (data, resp) = try? await URLSession.shared.data(for: asReq),
           let http = resp as? HTTPURLResponse, http.statusCode == 200,
           let info = try? JSONDecoder().decode(AutoStartInfo.self, from: data) {
            autoStartEnabled = info.enabled
            autoStartItem.state = info.enabled ? .on : .off
        }
    }

    @objc private func quitApp() {
        isQuitting = true
        stopOwnedDaemon()
        NSApp.terminate(nil)
    }

    // MARK: - Daemon Lifecycle

    private func runtimeFilePath() -> URL {
        let home = FileManager.default.homeDirectoryForCurrentUser
        return home
            .appendingPathComponent("Library/Application Support/LLMHub", isDirectory: true)
            .appendingPathComponent("runtime.json")
    }

    private func checkHealthyLLMHub(url: URL) async -> Bool {
        let healthURL = url.appendingPathComponent("health")
        var req = URLRequest(url: healthURL)
        req.timeoutInterval = 0.8
        do {
            let (data, resp) = try await URLSession.shared.data(for: req)
            guard let http = resp as? HTTPURLResponse, http.statusCode == 200 else { return false }
            if let info = try? JSONDecoder().decode(RuntimeInfo.self, from: data) {
                return info.service == "llm-hubd"
            }
            return false
        } catch {
            return false
        }
    }

    private func discoverRunningDaemon() async -> URL? {
        // 1. Check runtime.json first
        if let data = try? Data(contentsOf: runtimeFilePath()),
           let info = try? JSONDecoder().decode(RuntimeInfo.self, from: data),
           let addr = info.addr,
           let url = URL(string: "http://\(addr)"),
           await checkHealthyLLMHub(url: url) {
            return url
        }
        // 2. Probe 8790..8799 for an existing llm-hubd
        for port in 8790...8799 {
            if let url = URL(string: "http://127.0.0.1:\(port)"),
               await checkHealthyLLMHub(url: url) {
                return url
            }
        }
        return nil
    }

    private func spawnBundledDaemon() {
        stopOwnedDaemon()
        guard let execDir = Bundle.main.executableURL?.deletingLastPathComponent() else { return }
        let daemonURL = execDir.appendingPathComponent("llm-hubd")
        guard FileManager.default.isExecutableFile(atPath: daemonURL.path) else {
            NSLog("[LLM Hub] bundled llm-hubd missing at %@", daemonURL.path)
            return
        }
        let proc = Process()
        proc.executableURL = daemonURL
        proc.arguments = []
        proc.standardOutput = FileHandle.nullDevice
        proc.standardError = FileHandle.nullDevice
        do {
            try proc.run()
            daemonProcess = proc
        } catch {
            NSLog("[LLM Hub] failed to start llm-hubd: %@", error.localizedDescription)
        }
    }

    private func stopOwnedDaemon() {
        guard let proc = daemonProcess else { return }
        if proc.isRunning {
            proc.terminate()
            proc.waitUntilExit()
        }
        daemonProcess = nil
    }

    private func ensureDaemonAndLoad(forceSpawn: Bool = false) async {
        if !forceSpawn, let existing = await discoverRunningDaemon() {
            activeBaseURL = existing
            loadDashboard(url: existing)
            return
        }

        spawnBundledDaemon()

        for _ in 0..<40 {
            if let ready = await discoverRunningDaemon() {
                activeBaseURL = ready
                loadDashboard(url: ready)
                return
            }
            try? await Task.sleep(nanoseconds: 150_000_000)
        }

        statusInfoItem.title = "网关状态：启动超时"
        hideNativeSplash()
    }

    private func loadDashboard(url: URL) {
        let hostPort = url.host.map { h in url.port.map { "\(h):\($0)" } ?? h } ?? url.absoluteString
        statusInfoItem.title = "运行中 · \(hostPort)"
        window.title = "LLM Hub · \(hostPort)"
        webView.load(URLRequest(url: url))
        startTelemetryLoop()
    }

    // MARK: - WKNavigationDelegate & WKUIDelegate

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        hideNativeSplash()
    }

    func webView(
        _ webView: WKWebView,
        decidePolicyFor navigationAction: WKNavigationAction,
        decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
    ) {
        if let url = navigationAction.request.url,
           let host = url.host,
           host != "127.0.0.1" && host != "localhost" {
            NSWorkspace.shared.open(url)
            decisionHandler(.cancel)
            return
        }
        decisionHandler(.allow)
    }

    func webView(
        _ webView: WKWebView,
        createWebViewWith configuration: WKWebViewConfiguration,
        for navigationAction: WKNavigationAction,
        windowFeatures: WKWindowFeatures
    ) -> WKWebView? {
        if let url = navigationAction.request.url {
            NSWorkspace.shared.open(url)
        }
        return nil
    }

    func webView(
        _ webView: WKWebView,
        runJavaScriptConfirmPanelWithMessage message: String,
        initiatedByFrame frame: WKFrameInfo,
        completionHandler: @escaping (Bool) -> Void
    ) {
        let alert = NSAlert()
        alert.messageText = "LLM Hub 确认"
        alert.informativeText = message
        alert.addButton(withTitle: "确定")
        alert.addButton(withTitle: "取消")
        let resp = alert.runModal()
        completionHandler(resp == .alertFirstButtonReturn)
    }

    func webView(
        _ webView: WKWebView,
        runJavaScriptAlertPanelWithMessage message: String,
        initiatedByFrame frame: WKFrameInfo,
        completionHandler: @escaping () -> Void
    ) {
        let alert = NSAlert()
        alert.messageText = "LLM Hub"
        alert.informativeText = message
        alert.addButton(withTitle: "好")
        alert.runModal()
        completionHandler()
    }
}

MainActor.assumeIsolated {
    let app = NSApplication.shared
    let delegate = AppDelegate()
    app.delegate = delegate
    app.run()
}
