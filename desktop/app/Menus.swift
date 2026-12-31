import AppKit
import WebKit

extension Studio {
    func menus() {
        guard let menu=NSApp.mainMenu, let root=menu.items.first?.submenu else {return}
        func item(_ m:NSMenu,_ name:String,_ action:Selector,_ key:String="",_ target:AnyObject?=nil) {
            let entry=m.addItem(withTitle:name,action:action,keyEquivalent:key)
            entry.target=target
        }
        root.removeAllItems()
        item(root,t("About Minka","Acerca de Minka"),#selector(about),"",self)
        root.addItem(.separator())
        item(root,t("Hide Minka","Ocultar Minka"),#selector(NSApplication.hide(_:)),"h")
        item(root,t("Quit Minka","Salir de Minka"),#selector(NSApplication.terminate(_:)),"q",NSApp)
        if let edit=menu.items[1].submenu, isES {
            edit.title="Edición"
            for (entry,title) in zip(edit.items,["Deshacer","Cortar","Copiar","Pegar","Seleccionar todo"]) {entry.title=title}
        }
        if let roles=menu.items[2].submenu {
            roles.title=t("Workspace","Espacio")
            roles.items[0].title=t("Creator","Creador")
            roles.items[1].title=t("Reviewer","Revisor")
            roles.items[2].title=t("Close","Cerrar")
            roles.addItem(.separator())
            item(roles,t("Archive and start fresh…","Archivar y volver a empezar…"),#selector(archive),"",self)
        }
        let display=NSMenu(title:t("View","Visualización"))
        item(display,t("Zoom in","Acercar"),#selector(bigger),"=",self)
        item(display,t("Zoom out","Alejar"),#selector(smaller),"-",self)
        item(display,t("Actual size","Tamaño real"),#selector(actual),"0",self)
        display.addItem(.separator())
        item(display,t("Minimize","Minimizar"),#selector(NSWindow.performMiniaturize(_:)),"m")
        item(display,t("Toggle Full Screen","Alternar pantalla completa"),#selector(NSWindow.toggleFullScreen(_:)),"f")
        display.items.last?.keyEquivalentModifierMask=[.control,.command]
        menu.addItem(withTitle:display.title,action:nil,keyEquivalent:"").submenu=display
        let help=NSMenu(title:t("Help","Ayuda"))
        item(help,t("A three-minute review","Una revisión en tres minutos"),#selector(guide),"?",self)
        menu.addItem(withTitle:help.title,action:nil,keyEquivalent:"").submenu=help
    }
    @objc private func bigger() {zoom(0.1)}
    @objc private func smaller() {zoom(-0.1)}
    @objc private func actual() {zoom(0)}
    private func zoom(_ step:Double) {
        let z=step==0 ? 1 : min(1.7,max(0.8,(pageViews.first?.pageZoom ?? 1)+step))
        for view in pageViews {view.pageZoom=z}
    }
    @objc private func about() {
        let app=String(engine?.build?.desktop.prefix(12) ?? "")
        let runtime=String(engine?.build?.controller.prefix(12) ?? "")
        NSApp.orderFrontStandardAboutPanel(options:[.applicationVersion:"0.9 · Apple Silicon",.version:app,
          .credits:NSAttributedString(string:"Minka · \(t("Local review","Revisión local"))\n\(t("Controller","Motor")) \(runtime)\n\(t("Synthetic tickets · No cloud access","Tickets sintéticos · Sin acceso cloud"))")])
    }
    @objc private func guide() {
        guard let window=desk?.mainWindow else {return}
        let alert=NSAlert()
        alert.messageText=t("From a ticket to a verified local service","De un ticket a un servicio local verificado")
        alert.informativeText=t("""
        ⌘1   Create a ticket or import the synthetic issue in Sources.

        ⌘2   Read the exact SPEC and its checks. Request changes, then revise with ⌘1. Review the new digest before approving.

        Check that build and QA reference the same commit. Approve local release separately. Verify the three HTTP outcomes and roll back.

        Both roles are local test sessions. The template runs offline. AWS remains a plan.
        ""","""
        ⌘1   Crea un ticket o importa la incidencia sintética desde Fuentes.

        ⌘2   Revisa la SPEC y sus pruebas. Solicita cambios y corrige con ⌘1. Comprueba el nuevo hash antes de aprobar.

        Confirma el mismo commit en build y QA. Aprueba por separado el lanzamiento local. Verifica las tres respuestas HTTP y revierte el servicio.

        Ambos roles son de prueba. Se usa una plantilla local. AWS sigue en fase de plan.
        """)
        alert.beginSheetModal(for:window)
    }
}
