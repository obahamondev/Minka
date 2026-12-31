import AppKit

// Render the existing two woven vectors at each Finder icon size without
// relying on an SVG renderer or re-scaling the small favicon.
func shape() -> NSBezierPath {
    let path = NSBezierPath()
    func p(_ x: CGFloat, _ y: CGFloat) -> NSPoint { NSPoint(x:x,y:128-y) }
    var current=p(60.5,99.5)
    path.move(to:current)
    func line(_ x:CGFloat,_ y:CGFloat) { current=p(x,y); path.line(to:current) }
    func quad(_ x:CGFloat,_ y:CGFloat,_ a:CGFloat,_ b:CGFloat) {
        let q=p(x,y), end=p(a,b)
        func control(_ r:NSPoint) -> NSPoint { NSPoint(x:(r.x+2*q.x)/3,y:(r.y+2*q.y)/3) }
        path.curve(to:end,controlPoint1:control(current),controlPoint2:control(end))
        current=end
    }
    line(59,101); quad(45,115,31,101); line(8,78); quad(-6,64,8,50)
    line(31,27); quad(45,13,59,27); line(82,50); quad(96,64,82,78)
    line(78.5,81.5); line(67.5,70.5); line(72,66); quad(74,64,72,62)
    line(47,37); quad(45,35,43,37); line(32,48); line(27,48); line(27,53)
    line(22,53); line(22,58); line(17,58); line(17,70); line(22,70)
    line(22,75); line(27,75); line(27,80); line(32,80); line(43,91)
    quad(45,93,47,91); line(49.5,88.5); path.close()
    return path
}
func color(_ rgb: Int) -> NSColor {
    NSColor(srgbRed: CGFloat((rgb>>16)&255)/255,green:CGFloat((rgb>>8)&255)/255,blue:CGFloat(rgb&255)/255,alpha:1)
}
for size in [16,32,128,256,512] {
    for scale in 1...2 {
        let n = size*scale
        let rep=NSBitmapImageRep(bitmapDataPlanes:nil,pixelsWide:n,pixelsHigh:n,bitsPerSample:8,samplesPerPixel:4,hasAlpha:true,isPlanar:false,colorSpaceName:.deviceRGB,bytesPerRow:0,bitsPerPixel:0)!
        let context = NSGraphicsContext(bitmapImageRep:rep)!
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current=context
        let unit=CGFloat(n)/1024
        context.cgContext.scaleBy(x:unit,y:unit)
        let card=NSBezierPath(roundedRect:NSRect(x:100,y:100,width:824,height:824),xRadius:186,yRadius:186)
        let shadow=NSShadow()
        shadow.shadowColor=NSColor.black.withAlphaComponent(0.27)
        shadow.shadowBlurRadius=22*unit
        shadow.shadowOffset=NSSize(width:0,height:-12*unit)
        NSGraphicsContext.saveGraphicsState()
        shadow.set(); color(0x0B1224).setFill();card.fill()
        NSGraphicsContext.restoreGraphicsState()
        NSGradient(colors:[color(0x090F21),color(0x1A2342),color(0x27395A)])!.draw(in:card,angle:70)
        NSColor.white.withAlphaComponent(0.19).setStroke(); card.lineWidth=4;card.stroke()
        let cg=context.cgContext
        cg.translateBy(x:512,y:512)
        let m: CGFloat = n <= 32 ? 5.65 : 5.32
        cg.scaleBy(x:m,y:m)
        cg.translateBy(x:-64,y:-64)
        let path=shape()
        for (i, colors) in [[0x0084B2,0x1DEBD2,0x10BFBE,0x009BAF],[0x6559F9,0xC490FF,0x916DFF,0x5F62EA]].enumerated() {
            if i==1 { cg.translateBy(x:128,y:128); cg.rotate(by:.pi) }
            NSGradient(colors:colors.map(color))!.draw(in:path,angle:106)
            NSColor.white.withAlphaComponent(0.21).setStroke(); path.lineWidth=0.45; path.stroke()
        }
        context.flushGraphics()
        NSGraphicsContext.restoreGraphicsState()
        let name = "icon_\(size)x\(size)" + (scale==2 ? "@2x" : "") + ".png"
        try rep.representation(using:.png,properties:[:])!.write(to:URL(fileURLWithPath:CommandLine.arguments[1]).appendingPathComponent(name))
    }
}
