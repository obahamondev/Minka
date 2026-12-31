// Explicit self-check only. The Go host refuses any nonempty test directory.
// The check drives the same native shell as an operator and has no ability
// to issue an actual worker grant, register identities or call a provider.
import AppKit
import WebKit

@MainActor
final class Rehearsal {
    private struct Step {
        let window:Int
        let name:String
        let expression:String
    }
    private let views:[WKWebView]
    private let choose:(Int)->Void
    private var index=0
    private var expiry=Date()
    private var steps=[Step]()
    #if MINKA_BUNDLE
    weak var host: Studio?
    #endif

    init(views:[WKWebView], choose:@escaping (Int)->Void) {
        self.views=views
        self.choose=choose
        func wait(_ role:Int,_ id:String,_ expression:String) {
            steps.append(Step(window:role,name:id,expression:expression))
        }
        func click(_ role:Int,_ id:String,_ selector:String) {
            wait(role,id,"(() => {const b=document.querySelector('\(selector)'); if(!b || b.disabled || !b.getClientRects().length)return false; b.click();return true})()")
        }
        func tap(_ role:Int,_ id:String) {
            click(role,id,"[data-ui=\(id)]")
        }
        wait(0,"creator-session","!!document.querySelector('.lr[data-actor=creator][data-connected=true]')")
        wait(1,"reviewer-session","!!document.querySelector('.lr[data-actor=reviewer][data-connected=true]') && !document.querySelector('[data-ui=new]')")
        wait(1,"empty-review-guide","!!document.querySelector('[data-ui=start-owner] kbd')")
        tap(0,"sources")
        wait(0,"real-provider-out","!!document.querySelector('[data-ui=real-disconnected]') && !document.querySelector('input[type=password]')")
        wait(0,"synthetic-github","!!document.querySelector('[data-provider=github][aria-pressed=true]')")
        tap(0,"source-connect")
        click(0,"open-events",".lr-experiments summary")
        tap(0,"source-deliver")
        wait(0,"hook-accepted","document.querySelector('[data-ui=hook-count]')?.textContent.includes('· 1') === true")
        tap(0,"source-deliver")
        wait(0,"duplicate-ignored","document.querySelector('[data-ui=source-note]')?.textContent.includes('Duplicate ignored') === true && document.querySelector('[data-ui=hook-count]')?.textContent.includes('· 1') === true")
        tap(0,"source-import")
        wait(0,"preview-issue","document.querySelector('[data-ui=preview-source]')?.textContent.includes('21') === true")
        tap(0,"confirm")
        wait(0,"creator-separation","!!document.querySelector('.lr[data-stage=awaiting_review]') && !document.querySelector('[data-ui=approve]')")
        wait(0,"handoff","document.querySelector('[data-ui=handoff]')?.textContent.includes('LAB-1') && !!document.querySelector('[data-ui=handoff] kbd')")
        click(1,"technical-spec","[data-stage-link=technical]")
        wait(1,"technical-focus","document.activeElement?.matches('[data-design=technical]') === true")
        wait(1,"document","document.querySelector('.lr-reader')?.textContent.includes('GET /pulse') === true")
        wait(1,"decision-identity","document.querySelector('[data-ui=decision-identity]')?.textContent.includes('LAB-1 · r1 · v3') === true && document.querySelector('[data-ui=reader-decision]')?.textContent.includes('LAB-1 · r1') === true")
        #if MINKA_BUNDLE
        click(1,"architecture","[data-design=architecture]")
        wait(1,"contract-local","document.querySelectorAll('[data-node]').length===2 && document.querySelector('[data-ui=map-checks]')?.textContent.includes('GET /pulse') === true")
        click(1,"service-proposal","[data-map=service]")
        tap(1,"map-open")
        wait(1,"service-graph","document.querySelectorAll('dialog[open] [data-node]').length===5 && Array.from(document.querySelectorAll('dialog[open] .ma img')).filter(i=>i.naturalWidth===80 && new URL(i.src).origin===location.origin).length===6 && document.querySelector('[data-ui=map-status]')?.textContent.includes('Not deployed')===true")
        click(1,"inspect-iam","[data-node=role]")
        wait(1,"no-app-iam","document.querySelector('.ma-inspect')?.textContent.includes('no IAM role')===true")
        tap(1,"map-close")
        wait(1,"closed-view","!document.querySelector('dialog[open]') && document.activeElement?.matches('[data-ui=map-open]')")
        click(1,"qa-proposal","[data-map=check]")
        wait(1,"qa-no-target","document.querySelector('[data-topology=check]')?.textContent.includes('No listener')===true && !document.querySelector('[data-node=ingress]')")
        click(1,"local-again","[data-map=local]")
        click(1,"technical-again","[data-design=technical]")
        #endif
        tap(1,"reader-decision")
        wait(1,"reader-return","document.activeElement?.matches('.lr-gate') === true")
        tap(1,"back-decision")
        wait(1,"decision-focus","document.activeElement?.matches('.lr-gate') === true")
        tap(1,"approve")
        wait(1,"proposal-focus","document.activeElement?.id === 'lr-decision-title'")
        // Trigger a real close followed by a different decision before WebKit sends close.
        wait(1,"change-decision","(() => {const d=document.querySelector('dialog[open]');const reject=document.querySelector('[data-ui=reject]');if(!d||!reject)return false;d.addEventListener('close',()=>{d.dataset.observed='yes'},{once:true});d.querySelector('button').click();reject.click();return true})()")
        wait(1,"late-close","document.querySelector('dialog[open][data-observed=yes] #lr-decision-title')?.textContent.trim()==='Request changes' && !!document.querySelector('[data-ui=reason]')")
        click(1,"back-without-approval","dialog[open] .lr-between button")
        wait(1,"no-approval","!document.querySelector('dialog[open]') && !document.querySelector('[data-ui=decide]') && !!document.querySelector('.lr[data-stage=awaiting_review]')")
        tap(1,"approve")
        wait(1,"exact-pin","/^sha256:[a-f0-9]{64}$/.test(document.querySelector('.lr-decision-data code')?.textContent || '')")
        tap(1,"decide")
        wait(0,"build-and-qa","!!document.querySelector('.lr[data-stage=awaiting_release]') && !!document.querySelector('[data-artifact=\"package.zip\"]') && !document.querySelector('[data-ui=release]')")
        click(1,"open-code","[data-stage-link=code]")
        wait(1,"source","document.querySelector('.lr-code')?.textContent.includes('func routes()') === true")
        click(1,"build-receipt","[data-stage-link=build]")
        wait(1,"build-focus","document.activeElement?.matches('[data-result=build]') === true")
        click(1,"qa-receipt","[data-stage-link=qa]")
        wait(1,"qa-focus","document.activeElement?.matches('[data-result=qa]') === true")
        wait(1,"three-tests","document.querySelector('.lr-details')?.textContent.includes('3/3') === true")
        click(1,"delivery","[data-stage-link=delivery]")
        wait(1,"separate-deliverables","!!document.querySelector('[data-ui=native-target]') && !!document.querySelector('[data-ui=local-service-image]')")
        wait(1,"image","!!document.querySelector('[data-artifact=\"validation.oci.tar\"]') && /^sha256:[a-f0-9]{64}$/.test(document.querySelector('[data-ui=oci-digest]')?.textContent || '')")
        wait(1,"latest-event","document.querySelector('[data-ui=last-event]')?.textContent.includes('6/7') === true")
        tap(1,"service-plan")
        wait(1,"service-direct","document.activeElement?.matches('[data-ui=target-service][aria-pressed=true]') && document.querySelectorAll('.lr-hold li').length === 11")
        wait(1,"cloud-unavailable","document.querySelector('[data-ui=cloud-status]')?.textContent.includes('Not deployed') === true && !document.querySelector('[data-artifact=\"aws-review.zip\"]')")
        tap(1,"target-check")
        wait(1,"blocked-cloud","!!document.querySelector('[data-ui=aws-blocked]') && document.querySelectorAll('.lr-hold li').length === 10")
        tap(1,"plan-check")
        wait(1,"reviewed-templates","!!document.querySelector('[data-ui=plan-match]') && /^sha256:[a-f0-9]{64}$/.test(document.querySelector('[data-ui=plan-digest]')?.textContent || '')")
        tap(1,"target-service")
        wait(1,"service-digest","!!document.querySelector('[data-ui=no-service-price]') && /^sha256:[a-f0-9]{64}$/.test(document.querySelector('[data-ui=service-digest]')?.textContent || '') && document.querySelector('[data-ui=bound-image]')?.textContent.includes(document.querySelector('[data-ui=service-digest]').textContent.slice(7,17)) && !!document.querySelector('[data-ui=aws-blocked]') && !!document.querySelector('[data-artifact=\"service.oci.tar\"]') && document.querySelectorAll('.lr-hold li').length===11")
        wait(1,"pinned-handoff","!!document.querySelector('[data-artifact=\"aws-review.zip\"]') && document.querySelector('[data-ui=handoff-command]')?.textContent.includes(document.querySelector('[data-ui=plan-digest]').textContent) === true")
        wait(1,"first-service-policy","document.querySelector('[data-ui=cloud-recovery]')?.textContent.includes('COMPLETED') === true")
        tap(1,"delivery-local")
        tap(1,"release")
        wait(1,"package-pin","[...document.querySelectorAll('.lr-decision-data code')].filter(e=>/^sha256:[a-f0-9]{64}$/.test(e.textContent)).length>=3")
        tap(1,"decide")
        wait(0,"loopback","!!document.querySelector('.lr[data-stage=live]') && document.querySelector('[data-ui=address]')?.textContent.startsWith('http://127.0.0.1:')===true")
        tap(0,"lang")
        tap(0,"theme")
        wait(0,"locale","document.documentElement.lang==='es' && document.documentElement.dataset.theme==='light'")
        wait(1,"appearance-only","document.documentElement.lang==='es' && document.documentElement.dataset.theme==='light' && !!document.querySelector('.lr[data-actor=reviewer]') && !document.querySelector('[data-ui=new]')")
        tap(0,"jump-cloud")
        wait(0,"spanish-service","document.querySelector('[data-ui=target-service][aria-pressed=true]') !== null && document.querySelector('[data-ui=cloud-recovery]')?.textContent.includes('Sin release anterior') === true")
        tap(0,"rollback")
        wait(1,"rolled-back","!!document.querySelector('.lr[data-stage=rolled_back]')")
        tap(1,"receipt-link")
        wait(1,"receipt-focus","document.activeElement?.matches('[data-ui=trace-check]') === true")
        tap(1,"trace-check")
        wait(1,"receipt-pin","/^sha256:[a-f0-9]{64}$/.test(document.querySelector('[data-ui=trace-digest]')?.textContent || '')")
        click(1,"inspect-events","[data-view=history]")
        wait(1,"rollback-event","!!document.querySelector('[data-event=rollback_checked]')")
        tap(1,"runtime")
        tap(1,"logout")
        wait(1,"revoked","!!document.querySelector('[role=alert]') && !document.querySelector('.lr-shell')")
        wait(0,"other-session","!!document.querySelector('.lr[data-stage=rolled_back] .lr-shell')")
    }

    func start(){
        expiry=Date().addingTimeInterval(30)
        advance()
    }
    private func advance() {
        if index>=steps.count {
            #if MINKA_BUNDLE
            host?.finishCheck(steps.count)
            #else
            FileHandle.standardOutput.write(Data("WebKit native checks passed = \(steps.count)\n".utf8))
            NSApp.terminate(nil)
            #endif
            return
        }
        let step=steps[index]
        if Date()>expiry {
            #if MINKA_BUNDLE
            host?.failed(step.name)
            #else
            FileHandle.standardOutput.write(Data("WebKit stopped at \(step.name)\n".utf8))
            exit(4)
            #endif
            return
        }
        choose(step.window)
        views[step.window].evaluateJavaScript(step.expression) { [weak self] answer,_ in
            guard let self=self else { return }
            if let passed=answer as? Bool, passed {
                self.index += 1
                #if MINKA_BUNDLE
                if let host = self.host, host.record(step.name, view: self.views[step.window], resume: { [weak self] in
                    self?.expiry = Date().addingTimeInterval(25)
                    self?.advance()
                }) { return }
                #endif
                let next=self.steps.indices.contains(self.index) ? self.steps[self.index].name : ""
                self.expiry=Date().addingTimeInterval(["build-and-qa","loopback"].contains(next) ? 195 : 25)
            }
            DispatchQueue.main.asyncAfter(deadline:.now()+0.22) { [weak self] in self?.advance() }
        }
    }
}
