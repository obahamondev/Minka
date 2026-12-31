import AppKit
import WebKit

// Only a fresh UUID-scoped harness can exercise these checks. No access to
// another application's windows, to the owner's workspace or to a provider.
extension Studio {
    func checkReady(_ mode:CheckMode) {
        report.append("isolated-roles-connected")
        guard let window=desk?.mainWindow,let menu=NSApp.mainMenu?.items[2].submenu else {failed("menu");return}
        window.orderBack(nil)
        window.displayIfNeeded()
        if let root=engine?.root {
            let scope="\(getpid()) \(window.windowNumber)"
            try? Data(scope.utf8).write(to:root.appendingPathComponent("window-"+mode.rawValue),options:.withoutOverwriting)
        }
        menu.performActionForItem(at:1)
        guard tabs?.selectedSegment==1 else {failed("review-menu");return}
        menu.performActionForItem(at:0)
        guard tabs?.selectedSegment==0 else {failed("create-menu");return}
        report.append("role-menu")
        guard mode != .exercise else {return}
        let check=mode == .resume ?
            "!!document.querySelector('.lr[data-stage=rolled_back]') && document.querySelectorAll('.lr-stages li').length===7 && document.body.innerText.includes('LAB-1')" :
            "!!document.querySelector('[data-ui=new]') && !document.querySelector('.lr-stages')"
        pageViews[0].evaluateJavaScript(check) { [weak self] value,_ in
            guard let self=self else {return}
            guard value as? Bool == true else {self.failed("workspace-check");return}
            self.report.append(mode == .resume ? "restart-seven-stages" : "fresh")
            self.capture("workspace",view:self.pageViews[0]) { [weak self] in self?.finishCheck(0) }
        }
    }

    func record(_ name:String,view:WKWebView,resume:@escaping () -> Void) -> Bool {
        report.append(name)
        guard ["handoff","contract-local","service-graph","three-tests","service-digest","spanish-service","receipt-pin"].contains(name) else {return false}
        capture(name,view:view,resume:resume)
        return true
    }
    private func capture(_ name:String,view:WKWebView,resume:@escaping ()->Void) {
        guard let run=engine,run.mode != nil,let window=desk?.mainWindow else {failed("check");return}
        let filename = name+".png"
        window.displayIfNeeded()
        DispatchQueue.main.asyncAfter(deadline:.now()+0.35) { [weak self] in
            let cfg=WKSnapshotConfiguration()
            cfg.afterScreenUpdates=true
            view.takeSnapshot(with:cfg) { [weak self] image,_ in
                guard let self=self,let image=image,let content=window.contentView,
                      let rep=content.bitmapImageRepForCachingDisplay(in:content.bounds) else { self?.failed("snapshot");return }
                // AppKit's view cache does not contain remote WebKit layers.
                // Capture only our *own* content and the exact current WK surface.
                content.cacheDisplay(in:content.bounds,to:rep)
                let native=NSImage(size:content.bounds.size)
                native.addRepresentation(rep)
                let combined=NSImage(size:content.bounds.size)
                combined.lockFocus()
                window.backgroundColor.setFill()
                content.bounds.fill()
                native.draw(in:content.bounds)
                image.draw(in:view.convert(view.bounds,to:content))
                combined.unlockFocus()
                guard let data=combined.tiffRepresentation,
                      let png=NSBitmapImageRep(data:data)?.representation(using:.png,properties:[:]),
                      (try? png.write(to:run.root.appendingPathComponent(filename),options:.withoutOverwriting)) != nil
                else { self.failed("snapshot-file");return }
                self.snapshots.append(filename)
                resume()
            }
        }
    }
    func finishCheck(_ count:Int) {
        guard engine?.mode != nil, let menu=NSApp.mainMenu?.items.first?.submenu,
              let index=menu.items.firstIndex(where:{$0.action == #selector(NSApplication.terminate(_:)) && $0.keyEquivalent=="q"}) else {
            failed("quit-action");return
        }
        report.append("checks-\(count)")
        report.append("menu-quit")
        menu.performActionForItem(at:index)
    }

    func writeCheck(clean:Bool,run:LocalRuntime) {
        guard let mode=run.mode else {return}
        let results:[String:Any]=["source":run.build?.desktop ?? "", "controller":run.build?.controller ?? "",
            "case":mode.rawValue,"status":failure ?? (clean ? "ok":"shutdown-failed"),"checks":report,
            "screens":snapshots,"port":lastPort,"process":getpid(),"controllerStopped":clean,
            "runtimeRemoved":!FileManager.default.fileExists(atPath:run.work.path),
            "template":true,"operatorSession":false,"modelCalls":0,"aws":false]
        if let data=try? JSONSerialization.data(withJSONObject:results,options:[.prettyPrinted,.sortedKeys]) {
            try? data.write(to:run.root.appendingPathComponent(String(mode.rawValue.dropFirst(2))+".json"),options:.withoutOverwriting)
        }
    }
}
