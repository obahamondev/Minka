// Native host for the embedded, loopback-only Nuxt console. The two temporary
// browser stores never share cookies, third-party logins or durable sessions.
import AppKit
import Foundation
import Security
import WebKit

struct Launch: Decodable {
    let origin: String
    let leaf: Data
    let creator: String?
    let reviewer: String?
}

@MainActor
final class Desk: NSObject, NSApplicationDelegate, NSWindowDelegate,
                  WKNavigationDelegate, WKDownloadDelegate {
    private let host: String
    private let port: Int
    private let certificate: Data
    private var initial: Launch?
    private let check: Bool
    private let reader: Bool
    #if MINKA_BUNDLE
    weak var studio: Studio?
    var mainWindow: NSWindow { window }
    func reveal() {
        window.makeKeyAndOrderFront(nil)
        window.makeFirstResponder(views[visibleRole])
    }
    func detach() {
        for view in views {
            view.navigationDelegate = nil
            view.stopLoading()
            view.removeFromSuperview()
        }
        window.delegate = nil
        window.orderOut(nil)
        window.close()
        tester = nil
    }
    #else
    private let parent = getppid()
    #endif
    private var views = [WKWebView]()
    private var window: NSWindow!
    private var tabs: NSSegmentedControl!
    private var visibleRole = 0
    private var displayChange = 0
    private var tester: Rehearsal?

    init?(_ setup: Launch, check: Bool, reader: Bool) {
        self.reader = reader
        if reader {
            // A real account signs in through the standard Minka control plane.
            guard setup.creator == nil, setup.reviewer == nil else { return nil }
        } else {
            guard let creator = setup.creator, let reviewer = setup.reviewer, creator != reviewer,
                  [creator, reviewer].allSatisfy({ $0.range(of: "^[a-f0-9]{48}$", options: .regularExpression) != nil })
            else { return nil }
        }
        guard let address = URL(string: setup.origin), let p = address.port,
              (1024...65535).contains(p), setup.origin == "https://127.0.0.1:\(p)",
              SecCertificateCreateWithData(nil, setup.leaf as CFData) != nil else { return nil }
        host = "127.0.0.1"
        port = p
        certificate = setup.leaf
        initial = setup
        self.check = check
        super.init()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        guard let setup = initial else { exit(2) }
        initial = nil
        let screen = NSScreen.main?.visibleFrame.size ?? NSSize(width: 1280, height: 800)
        let size = NSSize(width: min(max(760,screen.width - 36),1376),
                          height: min(max(560,screen.height - 58),930))
        window = NSWindow(contentRect: NSRect(origin: .zero, size: size),
                          styleMask: [.titled,.closable,.miniaturizable,.resizable],
                          backing: .buffered, defer: false)
        window.title = reader ? "Minka   ·   GitHub TEST   ·   Read only / Solo lectura" : "Minka   ·   Local review"
        window.minSize = NSSize(width: 480, height: 540)
        window.isReleasedWhenClosed = false
        window.center()
        window.delegate = self
        guard let body = window.contentView else { exit(2) }
        tabs = NSSegmentedControl(labels: ["Creator · Creador   ⌘1", "Reviewer · Revisor   ⌘2"],
                                  trackingMode: .selectOne, target: self, action: #selector(switchRole))
        tabs.translatesAutoresizingMaskIntoConstraints = false
        tabs.setAccessibilityLabel("Synthetic test sessions / Sesiones sintéticas de prueba")
        tabs.selectedSegment = 0
        tabs.isHidden = reader
        body.addSubview(tabs)
        NSLayoutConstraint.activate([
            tabs.topAnchor.constraint(equalTo: body.topAnchor, constant: 8),
            tabs.centerXAnchor.constraint(equalTo: body.centerXAnchor)
        ])
        let roles: [String?] = reader ? [nil] : [setup.creator, setup.reviewer]
        for (index,grant) in roles.enumerated() {
            let config = WKWebViewConfiguration()
            config.websiteDataStore = .nonPersistent()
            if !reader { config.applicationNameForUserAgent = "MinkaLocalDesk/1" }
            config.preferences.javaScriptCanOpenWindowsAutomatically = false
            let view = WKWebView(frame: .zero, configuration: config)
            view.translatesAutoresizingMaskIntoConstraints = false
            view.navigationDelegate = self
            view.allowsBackForwardNavigationGestures = false
            view.allowsLinkPreview = false
            view.isHidden = index != 0
            body.addSubview(view)
            NSLayoutConstraint.activate([
                view.leadingAnchor.constraint(equalTo: body.leadingAnchor),
                view.trailingAnchor.constraint(equalTo: body.trailingAnchor),
                view.topAnchor.constraint(equalTo: reader ? body.topAnchor : tabs.bottomAnchor, constant: reader ? 0 : 8),
                view.bottomAnchor.constraint(equalTo: body.bottomAnchor)
            ])
            views.append(view)
            guard let url = URL(string: setup.origin + (reader ? "/" : "/local")) else { exit(2) }
            var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 15)
            if let grant = grant { request.setValue(grant, forHTTPHeaderField: "X-Minka-Launch") }
            view.load(request)
        }
        #if MINKA_BUNDLE
        studio?.prepare(self, views: views, tabs: tabs)
        #else
        Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in
            Task { @MainActor in
                if let self = self, getppid() != self.parent { exit(0) }
            }
        }
        if check && reader {
            // Only the empty login surface is checked. Never read inputs,
            // submit a credential, or contact GitHub on a native check.
            checkReader(attempt: 0)
        } else if check {
            tester = Rehearsal(views: views, choose: { [weak self] in self?.show($0) })
            tester?.start()
        } else {
            menu()
            window.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
        }
    #endif
    }
    #if !MINKA_BUNDLE
    private func checkReader(attempt: Int) {
        guard attempt < 80 else { fail("reader-start"); return }
        let test = """
          !!document.querySelector('[data-testid="reader-entry"]') &&
          !!document.querySelector('input[name="password"]') &&
          !document.querySelector('.oauth,.lr')
        """
        views[0].evaluateJavaScript(test) { [weak self] value, _ in
            if let visible = value as? Bool, visible {
                FileHandle.standardOutput.write(Data("Minka reader · login surface verified\n".utf8))
                exit(0)
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) {
                self?.checkReader(attempt: attempt+1)
            }
        }
    }

    #else
    func openWindow(automate: Bool) {
        menu()
        studio?.menus()
        if automate {
            tester = Rehearsal(views: views, choose: { [weak self] in self?.show($0) })
            tester?.host = studio
            tester?.start()
        } else if !check {
            reveal()
        }
    }
    #endif
    private func menu() {
        let bar = NSMenu()
        let root = bar.addItem(withTitle: "Minka", action: nil, keyEquivalent: "")
        let appMenu = NSMenu(title: "Minka")
        appMenu.addItem(withTitle: "Quit Minka", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        root.submenu = appMenu
        let edit = NSMenu(title: "Edit")
        for (name,key,action) in [("Undo","z","undo:"),("Cut","x","cut:"),("Copy","c","copy:"),
                                  ("Paste","v","paste:"),("Select All","a","selectAll:")] {
            edit.addItem(withTitle:name, action:Selector(action), keyEquivalent:key)
        }
        bar.addItem(withTitle:"Edit", action:nil, keyEquivalent:"").submenu = edit
        if reader { NSApp.mainMenu = bar; return }
        let roles = NSMenu(title:"Sessions")
        for i in 0...1 {
            let item = roles.addItem(withTitle: i == 0 ? "Creator" : "Reviewer", action:#selector(selectRole(_:)), keyEquivalent:String(i+1))
            item.target = self
            item.tag = i
        }
        roles.addItem(withTitle:"Close",action:#selector(NSWindow.performClose(_:)),keyEquivalent:"w")
        bar.addItem(withTitle:"Sessions", action:nil, keyEquivalent:"").submenu = roles
        NSApp.mainMenu = bar
    }

    @objc private func switchRole() { show(tabs.selectedSegment) }
    @objc private func selectRole(_ sender: NSMenuItem) { show(sender.tag) }
    private func show(_ index:Int) {
        guard views.indices.contains(index) else { return }
        guard !reader, index != visibleRole else { return }
        let previous = views[visibleRole]
        visibleRole = index
        displayChange += 1
        let expected = displayChange
        tabs.selectedSegment = index
        for (i,view) in views.enumerated() { view.isHidden = i != index }
        // Two appearance bits only. No page-supplied text, identity, ticket,
        // authorization, storage or callable native bridge crosses sessions.
        let read = """
            (() => {
              const doc = document.documentElement
              if (location.pathname !== '/local' || !document.querySelector('.lr-shell') ||
                  !['en','es'].includes(doc.lang) || !['dark','light'].includes(doc.dataset.theme)) return -1
              return (doc.lang === 'es' ? 2 : 0) + (doc.dataset.theme === 'light' ? 1 : 0)
            })()
            """
        previous.evaluateJavaScript(read) { [weak self] answer, error in
            guard let self = self, error == nil, self.displayChange == expected,
                  let mode = answer as? Int, (0...3).contains(mode) else { return }
            let update = """
                if (location.pathname !== '/local' || !document.querySelector('.lr-shell')) return
                const doc = document.documentElement
                if ((doc.lang === 'es') !== spanish) document.querySelector('.lr-top [data-ui=lang]')?.click()
                if ((doc.dataset.theme === 'light') !== light) document.querySelector('.lr-top [data-ui=theme]')?.click()
                """
            self.views[index].callAsyncJavaScript(update, arguments: ["spanish": mode >= 2, "light": mode % 2 == 1],
                                                 in: nil, in: .page, completionHandler: nil)
        }
        #if MINKA_BUNDLE
        studio?.selected(index)
        #endif
        if !check { window.makeFirstResponder(views[index]) }
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { fail("web-process") }
    private func fail(_ stage:String) {
        #if MINKA_BUNDLE
        studio?.failed(stage)
        #else
        FileHandle.standardOutput.write(Data(("Minka local window stopped at " + stage + "\n").utf8))
        exit(3)
        #endif
    }
    private func allowed(_ url: URL?) -> Bool {
        guard let url = url, url.scheme == "https", url.host == host, url.port == port,
              url.user == nil, url.password == nil, url.query == nil, url.fragment == nil else { return false }
        if reader { return url.path == "/" }
        return url.path == "/local" || (url.path.hasPrefix("/api/v1/local/") && url.path.contains("/artifacts/"))
    }
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard allowed(action.request.url), action.request.httpMethod == "GET",
              action.targetFrame?.isMainFrame == true else { decisionHandler(.cancel); return }
        if reader {
            decisionHandler(action.shouldPerformDownload ? .cancel : .allow)
        } else if action.shouldPerformDownload {
            decisionHandler(action.request.url?.path.contains("/artifacts/") == true ? .download : .cancel)
        } else {
            decisionHandler(action.request.url?.path == "/local" ? .allow : .cancel)
        }
    }

    // Trust is confined to this server's exact leaf, host, port and lifetime.
    // Never accept a mismatched key or modify a system trust store.
    private func challenge(_ challenge: URLAuthenticationChallenge,
                           _ reply: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        let scope = challenge.protectionSpace
        guard scope.authenticationMethod == NSURLAuthenticationMethodServerTrust,
              scope.host == host, scope.port == port, scope.protocol == "https",
              challenge.previousFailureCount == 0,
              let trust = scope.serverTrust,
              let expected = SecCertificateCreateWithData(nil, certificate as CFData),
              SecTrustSetPolicies(trust, SecPolicyCreateSSL(true, host as CFString)) == errSecSuccess,
              SecTrustSetNetworkFetchAllowed(trust, false) == errSecSuccess,
              SecTrustSetAnchorCertificates(trust, [expected] as CFArray) == errSecSuccess,
              SecTrustSetAnchorCertificatesOnly(trust, true) == errSecSuccess,
              SecTrustEvaluateWithError(trust, nil),
              let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate],
              let leaf = chain.first, chain.count == 1, SecCertificateCopyData(leaf) as Data == certificate else {
            reply(.cancelAuthenticationChallenge, nil)
            return
        }
        reply(.useCredential, URLCredential(trust: trust))
    }
    func webView(_ webView: WKWebView, didReceive auth: URLAuthenticationChallenge,
                 completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        challenge(auth, completionHandler)
    }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        let code = (error as NSError).code
        if code != NSURLErrorCancelled { fail("navigation-\(code)") }
    }
    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) {
        download.delegate = self
    }
    func download(_ download: WKDownload, didReceive auth: URLAuthenticationChallenge,
                  completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        challenge(auth, completionHandler)
    }
    func download(_ download: WKDownload, willPerformHTTPRedirection response: HTTPURLResponse,
                  newRequest request: URLRequest, decisionHandler: @escaping (WKDownload.RedirectPolicy) -> Void) {
        decisionHandler(.cancel)
    }
    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse,
                  suggestedFilename: String, completionHandler: @escaping (URL?) -> Void) {
        guard !check, !reader, allowed(response.url), let http = response as? HTTPURLResponse, http.statusCode == 200,
              let name = response.url?.lastPathComponent,
              ["review.zip", "package.zip", "evidence.json", "aws-review.json", "aws-review.zip", "cd-receipt.json", "validation.oci.tar", "service.oci.tar"].contains(name) else {completionHandler(nil);return}
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "Minka-" + name
        panel.beginSheetModal(for: window) { code in
            guard code == .OK, let url = panel.url, url.isFileURL,
                  !FileManager.default.fileExists(atPath:url.path) else { completionHandler(nil); return }
            completionHandler(url)
        }
    }
}

#if !MINKA_BUNDLE
@main
struct Main {
    @MainActor static func main() {
        let raw = FileHandle.standardInput.readDataToEndOfFile()
        let args = CommandLine.arguments.dropFirst()
        let readTest = args.elementsEqual(["--reader-check"])
        let reader = args.elementsEqual(["--reader"]) || readTest
        let test = args.elementsEqual(["--presentation-check"]) || readTest
        guard test || reader || args.isEmpty, raw.count < 8192,
              let input = try? JSONDecoder().decode(Launch.self, from:raw),
              let desk = Desk(input, check:test, reader:reader) else {exit(2)}
        let app = NSApplication.shared
        app.setActivationPolicy(test ? .accessory : .regular)
        app.delegate = desk
        withExtendedLifetime(desk) { app.run() }
    }
}
#endif
