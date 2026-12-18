import AppKit
import CoreGraphics
import Foundation

// Renders a high-resolution golden coin + neural hub macOS iconset and packs it into AppIcon.icns.
let args = CommandLine.arguments
let outIcns = args.count > 1 ? args[1] : "AppIcon.icns"
let iconsetDir = outIcns + ".iconset"

let fm = FileManager.default
try? fm.removeItem(atPath: iconsetDir)
try fm.createDirectory(atPath: iconsetDir, withIntermediateDirectories: true)

func drawIcon(size: CGFloat) -> NSImage {
    let image = NSImage(size: NSSize(width: size, height: size))
    image.lockFocus()
    guard let ctx = NSGraphicsContext.current?.cgContext else {
        image.unlockFocus()
        return image
    }

    let rect = CGRect(x: 0, y: 0, width: size, height: size)
    let pad = size * 0.08
    let box = rect.insetBy(dx: pad, dy: pad)
    let corner = box.width * 0.225

    // 1. Sleek dark obsidian-espresso squircle background
    let squircle = CGPath(roundedRect: box, cornerWidth: corner, cornerHeight: corner, transform: nil)
    ctx.saveGState()
    ctx.addPath(squircle)
    ctx.clip()

    let cs = CGColorSpaceCreateDeviceRGB()
    let bgColors = [
        CGColor(colorSpace: cs, components: [0.16, 0.13, 0.09, 1.0])!,
        CGColor(colorSpace: cs, components: [0.07, 0.06, 0.05, 1.0])!
    ] as CFArray
    if let bgGrad = CGGradient(colorsSpace: cs, colors: bgColors, locations: [0.0, 1.0]) {
        ctx.drawLinearGradient(bgGrad, start: CGPoint(x: size * 0.2, y: size), end: CGPoint(x: size * 0.8, y: 0), options: [])
    }

    // Warm golden ambient aura behind coin
    let center = CGPoint(x: size * 0.5, y: size * 0.5)
    let glowColors = [
        CGColor(colorSpace: cs, components: [0.98, 0.76, 0.18, 0.48])!,
        CGColor(colorSpace: cs, components: [0.85, 0.48, 0.05, 0.14])!,
        CGColor(colorSpace: cs, components: [0.85, 0.48, 0.05, 0.0])!
    ] as CFArray
    if let glow = CGGradient(colorsSpace: cs, colors: glowColors, locations: [0.0, 0.55, 1.0]) {
        ctx.drawRadialGradient(glow, startCenter: center, startRadius: 0, endCenter: center, endRadius: box.width * 0.55, options: [])
    }
    ctx.restoreGState()

    // Subtle metallic rim on squircle
    ctx.saveGState()
    ctx.addPath(squircle)
    ctx.setStrokeColor(CGColor(colorSpace: cs, components: [0.96, 0.78, 0.30, 0.45])!)
    ctx.setLineWidth(max(1.5, size * 0.012))
    ctx.strokePath()
    ctx.restoreGState()

    // 2. Golden Coin Outer Medallion
    let outerR = box.width * 0.34
    let outerRect = CGRect(x: center.x - outerR, y: center.y - outerR, width: outerR * 2, height: outerR * 2)
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: -size * 0.02), blur: size * 0.05, color: CGColor(colorSpace: cs, components: [0, 0, 0, 0.55])!)
    ctx.addEllipse(in: outerRect)
    ctx.clip()
    let coinColors = [
        CGColor(colorSpace: cs, components: [1.0, 0.91, 0.54, 1.0])!,
        CGColor(colorSpace: cs, components: [0.96, 0.68, 0.12, 1.0])!,
        CGColor(colorSpace: cs, components: [0.74, 0.41, 0.04, 1.0])!
    ] as CFArray
    if let coinGrad = CGGradient(colorsSpace: cs, colors: coinColors, locations: [0.0, 0.52, 1.0]) {
        ctx.drawLinearGradient(coinGrad, start: CGPoint(x: center.x - outerR, y: center.y + outerR), end: CGPoint(x: center.x + outerR, y: center.y - outerR), options: [])
    }
    ctx.restoreGState()

    // Inner recessed coin face
    let innerR = outerR * 0.83
    let innerRect = CGRect(x: center.x - innerR, y: center.y - innerR, width: innerR * 2, height: innerR * 2)
    ctx.saveGState()
    ctx.addEllipse(in: innerRect)
    ctx.clip()
    let faceColors = [
        CGColor(colorSpace: cs, components: [0.22, 0.16, 0.07, 1.0])!,
        CGColor(colorSpace: cs, components: [0.11, 0.08, 0.04, 1.0])!
    ] as CFArray
    if let faceGrad = CGGradient(colorsSpace: cs, colors: faceColors, locations: [0.0, 1.0]) {
        ctx.drawLinearGradient(faceGrad, start: CGPoint(x: center.x, y: center.y + innerR), end: CGPoint(x: center.x, y: center.y - innerR), options: [])
    }
    ctx.restoreGState()

    // Crisp inner gold bevel stroke
    ctx.setStrokeColor(CGColor(colorSpace: cs, components: [1.0, 0.86, 0.42, 0.85])!)
    ctx.setLineWidth(max(1.0, size * 0.010))
    ctx.strokeEllipse(in: innerRect)

    // 3. Neural Hub Constellation inside the coin
    let orbitR = innerR * 0.56
    var nodes: [CGPoint] = []
    for i in 0..<6 {
        let angle = CGFloat(i) * (.pi / 3.0) + (.pi / 6.0)
        nodes.append(CGPoint(x: center.x + cos(angle) * orbitR, y: center.y + sin(angle) * orbitR))
    }

    // Spokes & outer hexagon
    ctx.saveGState()
    ctx.setStrokeColor(CGColor(colorSpace: cs, components: [0.99, 0.78, 0.28, 0.78])!)
    ctx.setLineWidth(max(1.2, size * 0.016))
    ctx.setLineCap(.round)
    for pt in nodes {
        ctx.move(to: center)
        ctx.addLine(to: pt)
    }
    for i in 0..<nodes.count {
        ctx.move(to: nodes[i])
        ctx.addLine(to: nodes[(i + 1) % nodes.count])
    }
    ctx.strokePath()
    ctx.restoreGState()

    // Orbital nodes
    let nodeR = size * 0.028
    for pt in nodes {
        let nr = CGRect(x: pt.x - nodeR, y: pt.y - nodeR, width: nodeR * 2, height: nodeR * 2)
        ctx.setFillColor(CGColor(colorSpace: cs, components: [1.0, 0.89, 0.50, 1.0])!)
        ctx.fillEllipse(in: nr)
    }

    // Center hub jewel
    let coreR = size * 0.062
    let coreRect = CGRect(x: center.x - coreR, y: center.y - coreR, width: coreR * 2, height: coreR * 2)
    ctx.saveGState()
    ctx.addEllipse(in: coreRect)
    ctx.clip()
    let jewelColors = [
        CGColor(colorSpace: cs, components: [1.0, 0.96, 0.76, 1.0])!,
        CGColor(colorSpace: cs, components: [0.98, 0.70, 0.14, 1.0])!
    ] as CFArray
    if let jg = CGGradient(colorsSpace: cs, colors: jewelColors, locations: [0.0, 1.0]) {
        ctx.drawRadialGradient(jg, startCenter: CGPoint(x: center.x - coreR * 0.25, y: center.y + coreR * 0.25), startRadius: 0, endCenter: center, endRadius: coreR, options: [])
    }
    ctx.restoreGState()

    image.unlockFocus()
    return image
}

func savePNG(_ image: NSImage, to path: String, px: Int) throws {
    guard let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: px,
        pixelsHigh: px,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
    ) else { return }
    rep.size = NSSize(width: px, height: px)
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
    image.draw(in: NSRect(x: 0, y: 0, width: px, height: px))
    NSGraphicsContext.restoreGraphicsState()
    if let data = rep.representation(using: .png, properties: [:]) {
        try data.write(to: URL(fileURLWithPath: path))
    }
}

let master = drawIcon(size: 1024)
let specs: [(String, Int)] = [
    ("icon_16x16.png", 16),
    ("icon_16x16@2x.png", 32),
    ("icon_32x32.png", 32),
    ("icon_32x32@2x.png", 64),
    ("icon_128x128.png", 128),
    ("icon_128x128@2x.png", 256),
    ("icon_256x256.png", 256),
    ("icon_256x256@2x.png", 512),
    ("icon_512x512.png", 512),
    ("icon_512x512@2x.png", 1024)
]

for (name, px) in specs {
    try savePNG(master, to: "\(iconsetDir)/\(name)", px: px)
}

let proc = Process()
proc.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
proc.arguments = ["-c", "icns", iconsetDir, "-o", outIcns]
try proc.run()
proc.waitUntilExit()
if proc.terminationStatus != 0 {
    fputs("iconutil failed with status \(proc.terminationStatus)\n", stderr)
    exit(1)
}
try? fm.removeItem(atPath: iconsetDir)
print("Generated \(outIcns)")
