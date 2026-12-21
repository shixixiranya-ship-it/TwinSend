import AppKit
let target=URL(fileURLWithPath:CommandLine.arguments[1],isDirectory:true)
try FileManager.default.createDirectory(at:target,withIntermediateDirectories:true)
for n in [16,32,128,256,512] {
  for scale in [1,2] {
    let sz=n*scale
    let bitmap=NSBitmapImageRep(bitmapDataPlanes:nil,pixelsWide:sz,pixelsHigh:sz,bitsPerSample:8,samplesPerPixel:4,hasAlpha:true,isPlanar:false,colorSpaceName:.deviceRGB,bytesPerRow:0,bitsPerPixel:0)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current=NSGraphicsContext(bitmapImageRep:bitmap)!
    NSGraphicsContext.current!.cgContext.scaleBy(x:CGFloat(sz)/1024,y:CGFloat(sz)/1024)
    let square=NSBezierPath(roundedRect:NSRect(x:76,y:76,width:872,height:872),xRadius:205,yRadius:205)
    NSGradient(starting:NSColor(srgbRed:0.26,green:0.33,blue:0.63,alpha:1),ending:NSColor(srgbRed:0.08,green:0.12,blue:0.27,alpha:1))!.draw(in:square,angle:-90)
    for i in [0,1] {
        NSGraphicsContext.saveGraphicsState()
        if i==1 {NSGraphicsContext.current!.cgContext.translateBy(x:1024,y:1024);NSGraphicsContext.current!.cgContext.scaleBy(x:-1,y:-1)}
        let color=i==1 ? NSColor.white : NSColor(srgbRed:0.56,green:0.97,blue:0.81,alpha:1)
        color.setStroke()
        let path=NSBezierPath()
        path.lineCapStyle = .round;path.lineJoinStyle = .round;path.lineWidth=67
        path.move(to:NSPoint(x:254,y:642));path.line(to:NSPoint(x:770,y:642))
        path.move(to:NSPoint(x:617,y:795));path.line(to:NSPoint(x:770,y:642));path.line(to:NSPoint(x:617,y:489))
        path.stroke();NSGraphicsContext.restoreGraphicsState()
    }
    NSGraphicsContext.restoreGraphicsState()
    let name="icon_\(n)x\(n)"+(scale==1 ? "":"@2x")+".png"
    try bitmap.representation(using:.png,properties:[:])!.write(to:target.appendingPathComponent(name))
  }
}
