import AppKit
import WebKit

@main
@MainActor final class Studio: NSObject, NSApplicationDelegate {
    static func main() {
        umask(0o077)
        let app = NSApplication.shared
        let owner = Studio()
        app.delegate = owner
        let isTest = CommandLine.arguments.dropFirst().contains { CheckMode(rawValue:$0) != nil }
        app.setActivationPolicy(isTest ? .accessory : .regular)
        withExtendedLifetime(owner) { app.run() }
    }
    var engine:LocalRuntime?
    var desk:Desk?
    var report=[String]()
    var snapshots=[String]()
    var pageViews=[WKWebView]()
    var tabs:NSSegmentedControl?
    var lastPort=0
    var failure:String?
    private var ready=false
    private var stopping=false
    private var reloading=false
    private var closed=false
    private var monitor:Timer?
    private var deadline:Timer?
    private var startup:NSWindow?
    private let io=DispatchQueue(label:"dev.minka.studio.start")
    var isES:Bool { Locale.preferredLanguages.first?.hasPrefix("es") == true }
    func t(_ en:String,_ es:String)->String {isES ? es : en}

    func applicationDidFinishLaunching(_ notification:Notification) { start() }
    func applicationSupportsSecureRestorableState(_ app:NSApplication)->Bool { true }
    func applicationShouldHandleReopen(_ app:NSApplication, hasVisibleWindows visible:Bool)->Bool {
        if !stopping && ready { desk?.reveal() }
        return true
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ app:NSApplication)->Bool {
        ready && !stopping && !reloading
    }
    func applicationShouldTerminate(_ app:NSApplication)->NSApplication.TerminateReply {
        if closed || engine == nil { return .terminateNow }
        reloading=false
        if !stopping { stop() }
        return .terminateLater
    }

    private func progress(_ message:String) {
        guard startup==nil, engine?.mode == nil else { return }
        let panel=NSWindow(contentRect:NSRect(x:0,y:0,width:384,height:166),
                           styleMask:[.titled,.closable],backing:.buffered,defer:false)
        panel.title="Minka"
        panel.isReleasedWhenClosed=false
        panel.standardWindowButton(.closeButton)?.isEnabled=false
        let mark=NSImageView(image:NSApp.applicationIconImage)
        mark.widthAnchor.constraint(equalToConstant:68).isActive=true
        mark.heightAnchor.constraint(equalToConstant:68).isActive=true
        let label=NSTextField(labelWithString:message)
        label.font = .systemFont(ofSize:14,weight:.medium)
        let spinner=NSProgressIndicator()
        spinner.style = .spinning
        spinner.controlSize = .small
        spinner.startAnimation(nil)
        let row=NSStackView(views:[spinner,label])
        row.orientation = .horizontal
        row.spacing=8
        let stack=NSStackView(views:[mark,row])
        stack.orientation = .vertical
        stack.spacing=12
        stack.translatesAutoresizingMaskIntoConstraints=false
        let parent=panel.contentView!
        parent.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo:parent.centerXAnchor),
                                     stack.centerYAnchor.constraint(equalTo:parent.centerYAnchor)])
        startup=panel
        panel.center()
        panel.makeKeyAndOrderFront(nil)
    }

    private func start() {
        report.removeAll()
        failure=nil
        ready=false
        closed=false
        stopping=false
        reloading=false
        do {
            let run=try LocalRuntime()
            engine=run
            progress(t("Opening your local workspace…","Abriendo tu espacio local…"))
            io.async {
                let opened=Result { try run.prepare() }
                DispatchQueue.main.async { [weak self] in
                    guard let self=self,!self.stopping else { return }
                    switch opened {
                    case .success(let input):
                        guard let desk=Desk(input,check:run.mode != nil,reader:false) else {
                            self.failed("session");return
                        }
                        self.desk=desk
                        self.lastPort=URL(string:input.origin)?.port ?? 0
                        desk.studio=self
                        desk.applicationDidFinishLaunching(Notification(name:NSApplication.didFinishLaunchingNotification))
                    case .failure(let error):
                        self.failed((error as? Startup).map { String(describing:$0) } ?? "start")
                    }
                }
            }
        } catch Startup.occupied {
            for app in NSRunningApplication.runningApplications(withBundleIdentifier:Bundle.main.bundleIdentifier ?? "")
                where app.processIdentifier != getpid() && app.bundleURL == Bundle.main.bundleURL {
                app.activate(options:[])
            }
            NSApp.terminate(nil)
        } catch { failed("workspace") }
    }

    func prepare(_ current:Desk, views:[WKWebView], tabs:NSSegmentedControl) {
        pageViews=views
        self.tabs=tabs
        let window=current.mainWindow
        window.title=t("Minka · Local workspace","Minka · Espacio local")
        if engine?.mode==nil { window.setFrameAutosaveName("Minka Studio") }
        tabs.setLabel(t("Creator   ⌘1","Creador   ⌘1"),forSegment:0)
        tabs.setLabel(t("Reviewer   ⌘2","Revisor   ⌘2"),forSegment:1)
        tabs.setToolTip(t("Submit or revise a ticket","Crea o revisa un ticket"),forSegment:0)
        tabs.setToolTip(t("Review a specific revision","Decide sobre una revisión concreta"),forSegment:1)
        tabs.controlSize = .regular
        tabs.setWidth(140,forSegment:0)
        tabs.setWidth(140,forSegment:1)
        tabs.setAccessibilityLabel(t("Local test roles","Roles de prueba locales"))
        for (idx,v) in views.enumerated() {
            v.setAccessibilityLabel(idx==0 ? t("Creator workspace","Espacio del creador") : t("Reviewer workspace","Espacio del revisor"))
        }
        window.contentView?.layoutSubtreeIfNeeded()
        deadline=Timer.scheduledTimer(withTimeInterval:20,repeats:false) { [weak self] _ in
            Task { @MainActor in
                if let self=self,!self.ready,!self.stopping {self.failed("connection-timeout")}
            }
        }
        waitForConsole(0)
    }
    private func waitForConsole(_ attempt:Int) {
        guard !stopping, failure==nil, let desk=desk, let run=engine else { return }
        guard attempt<110 else {failed("connection");return}
        guard run.process?.isRunning == true else { failed("controller");return }
        let script="!!document.querySelector('.lr[data-actor=creator][data-connected=true] .lr-shell')"
        pageViews[0].evaluateJavaScript(script) { [weak self] value,_ in
            guard let self=self,!self.stopping else {return}
            func retry() { DispatchQueue.main.asyncAfter(deadline:.now()+0.15) { [weak self] in self?.waitForConsole(attempt+1) } }
            guard value as? Bool == true else {retry();return}
            self.pageViews[1].evaluateJavaScript("!!document.querySelector('.lr[data-actor=reviewer][data-connected=true] .lr-shell')") { [weak self] answer,_ in
                guard let self=self,!self.stopping else {return}
                guard answer as? Bool == true else {retry();return}
                desk.openWindow(automate:run.mode == .exercise)
                self.startup?.orderOut(nil)
                self.startup?.close()
                self.startup=nil
                self.deadline?.invalidate()
                self.ready=true
                self.monitor=Timer.scheduledTimer(withTimeInterval:1,repeats:true) { [weak self] _ in
                    Task { @MainActor in
                        if let self=self,!self.stopping,self.engine?.process?.isRunning==false {self.failed("controller")}
                    }
                }
                if let check=run.mode { self.checkReady(check) }
            }
        }
    }
    func selected(_ index:Int) {
        guard engine?.mode==nil else {return}
        desk?.mainWindow.title = index==0 ? t("Minka · Creator","Minka · Creador") : t("Minka · Reviewer","Minka · Revisor")
    }

    @objc func archive() {
        guard ready,!stopping,engine?.mode==nil,let window=desk?.mainWindow else {return}
        let alert=NSAlert()
        alert.messageText=t("Archive this demo and start fresh?","¿Archivar esta demo y comenzar otra?")
        alert.informativeText=t("Minka will stop the local service and active work. Tickets and evidence stay in an archive on this Mac. The new workspace starts empty.",
                               "Minka detendrá el servicio y el trabajo local. Guardará los tickets y las evidencias en esta Mac. El nuevo espacio comenzará vacío.")
        alert.addButton(withTitle:t("Cancel","Cancelar"))
        alert.addButton(withTitle:t("Archive and restart","Archivar y reiniciar"))
        alert.beginSheetModal(for:window) { [weak self] reply in
            guard reply == .alertSecondButtonReturn,let self=self,!self.stopping else {return}
            self.reloading=true
            self.stop()
        }
    }

    func failed(_ code:String) {
        guard failure==nil,!stopping else {return}
        failure=code
        if engine?.mode==nil && !CommandLine.arguments.dropFirst().contains(where:{ CheckMode(rawValue:$0) != nil }) {
            let alert=NSAlert()
            alert.alertStyle = .warning
            alert.messageText=t("Minka could not open the local workspace","Minka no pudo abrir el espacio local")
            alert.informativeText=t("Quit and reopen the original app. Check available space and Git. Your journal is preserved.",
                                   "Vuelve a abrir la aplicación original. Comprueba el espacio y Git. El historial se conserva.")+"\n\n"+code
            alert.addButton(withTitle:t("Quit","Salir"))
            alert.runModal()
        }
        NSApp.terminate(nil)
    }

    private func stop() {
        guard !stopping,let run=engine else {return}
        stopping=true
        ready=false
        deadline?.invalidate()
        monitor?.invalidate()
        monitor=nil
        desk?.detach()
        pageViews=[]
        tabs=nil
        desk=nil
        progress(t("Saving your workspace…","Guardando tu espacio…"))
        io.async {
            let clean=run.shutdown()
            // .terminateLater enters a nested AppKit modal loop. A main-queue
            // dispatch can starve if Quit originated in an AppKit/WK callback.
            RunLoop.main.perform(inModes: [.common, .modalPanel, .default]) { [weak self] in
              MainActor.assumeIsolated {
                guard let self=self else {return}
                if self.reloading {
                    do {
                        guard clean else {throw Startup.controller}
                        try run.archive()
                        self.engine=nil
                        self.start()
                    } catch {self.stopping=false;self.reloading=false;self.failed("archive")}
                } else {
                    self.writeCheck(clean:clean,run:run)
                    self.closed=true
                    NSApp.reply(toApplicationShouldTerminate:true)
                }
              }
            }
        }
    }
}
