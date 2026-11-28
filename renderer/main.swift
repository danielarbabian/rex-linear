// rex-linear-render turns rex-linear's issue page into images the terminal
// can show with the Kitty graphics protocol.
//
// It loads the page in an offscreen WebKit view at the pane's width and cuts
// the result into strips, each a whole number of terminal rows tall, so the
// viewer can scroll by changing which rows it prints.
//
// stdin, one JSON object per line:
//   {"id": 1, "html": "…", "cols": 86, "cellW": 14, "cellH": 28, "scale": 2,
//    "tileRows": 32, "dir": "/tmp/rex-linear-123"}
// stdout, one JSON object per line:
//   {"id": 1, "tiles": ["/tmp/…/1-0.png", …], "rows": 120,
//    "links": [{"href": "rexlinear://issue/ENG-1", "x": 10, "y": 20, "w": 40, "h": 16}]}
//   {"id": 1, "error": "…"}
// Link positions are in CSS pixels from the top left of the page.

import AppKit
import WebKit

setvbuf(stdout, nil, _IOLBF, 0)

struct Job: Decodable {
    let id: Int
    let html: String
    let cols: Int
    let cellW: Double
    let cellH: Double
    let scale: Double
    let tileRows: Int
    let dir: String
}

func emit(_ obj: [String: Any]) {
    guard let d = try? JSONSerialization.data(withJSONObject: obj), let s = String(data: d, encoding: .utf8) else { return }
    print(s)
}

final class Renderer: NSObject, WKNavigationDelegate {
    let window: NSWindow
    let web: WKWebView
    var queue: [Job] = []
    var current: Job?

    override init() {
        // WebKit lays out and paints reliably only inside a window, so keep
        // one far off screen.
        window = NSWindow(contentRect: NSRect(x: -30000, y: -30000, width: 800, height: 600),
                          styleMask: [.borderless], backing: .buffered, defer: false)
        let config = WKWebViewConfiguration()
        web = WKWebView(frame: NSRect(x: 0, y: 0, width: 800, height: 600), configuration: config)
        super.init()
        web.navigationDelegate = self
        web.setValue(false, forKey: "drawsBackground")
        window.contentView = web
        window.isReleasedWhenClosed = false
        window.orderBack(nil)
    }

    func submit(_ job: Job) {
        // Only the newest page matters: drop any that are still waiting.
        queue = [job]
        if current == nil { next() }
    }

    func next() {
        guard !queue.isEmpty else { current = nil; return }
        let job = queue.removeFirst()
        current = job
        let width = Double(job.cols) * job.cellW / job.scale
        window.setContentSize(NSSize(width: width, height: 800))
        web.frame = NSRect(x: 0, y: 0, width: width, height: 800)
        web.loadHTMLString(job.html, baseURL: URL(string: "https://linear.app/"))
    }

    func fail(_ job: Job, _ message: String) {
        emit(["id": job.id, "error": message])
        next()
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        guard let job = current else { return }
        // Wait for images and fonts, then measure the page and find its links.
        let js = """
        await Promise.all([...document.images].map(i => i.complete ? 0 : new Promise(r => { i.onload = i.onerror = r })));
        await document.fonts.ready;
        const links = [];
        for (const a of document.querySelectorAll("a[href]")) {
          for (const r of a.getClientRects()) {
            links.push({ href: a.getAttribute("href"), x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height });
          }
        }
        return { height: Math.ceil(document.documentElement.scrollHeight), links };
        """
        web.callAsyncJavaScript(js, arguments: [:], in: nil, in: .page) { result in
            guard case .success(let value) = result, let info = value as? [String: Any],
                  let height = (info["height"] as? NSNumber)?.doubleValue else {
                return self.fail(job, "couldn't measure the page")
            }
            self.snapshot(job, height: height, links: info["links"] as? [[String: Any]] ?? [])
        }
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        if let job = current { fail(job, error.localizedDescription) }
    }

    func snapshot(_ job: Job, height: Double, links: [[String: Any]]) {
        let width = Double(job.cols) * job.cellW / job.scale
        let tileCSS = Double(job.tileRows) * job.cellH / job.scale
        let tiles = max(1, Int((height / tileCSS).rounded(.up)))
        let total = Double(tiles) * tileCSS
        window.setContentSize(NSSize(width: width, height: total))
        web.frame = NSRect(x: 0, y: 0, width: width, height: total)

        let pxW = Int(Double(job.cols) * job.cellW), pxH = Int(Double(job.tileRows) * job.cellH)
        var paths = [String](repeating: "", count: tiles)
        var remaining = tiles
        for i in 0..<tiles {
            let config = WKSnapshotConfiguration()
            config.rect = CGRect(x: 0, y: Double(i) * tileCSS, width: width, height: tileCSS)
            config.snapshotWidth = NSNumber(value: Double(pxW) / (NSScreen.main?.backingScaleFactor ?? 2))
            config.afterScreenUpdates = true
            web.takeSnapshot(with: config) { image, error in
                if let image, let png = Self.png(image, width: pxW, height: pxH) {
                    let path = "\(job.dir)/\(job.id)-\(i).png"
                    if (try? png.write(to: URL(fileURLWithPath: path))) != nil { paths[i] = path }
                }
                remaining -= 1
                if remaining == 0 {
                    if paths.contains("") { return self.fail(job, "couldn't draw the page") }
                    emit(["id": job.id, "tiles": paths, "rows": tiles * job.tileRows, "links": links])
                    self.next()
                }
            }
        }
    }

    /// Draws the snapshot into a bitmap of exactly the strip's pixel size.
    static func png(_ image: NSImage, width: Int, height: Int) -> Data? {
        guard let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: width, pixelsHigh: height,
                                         bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                         colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { return nil }
        rep.size = NSSize(width: width, height: height)
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        NSGraphicsContext.current?.imageInterpolation = .high
        image.draw(in: NSRect(x: 0, y: 0, width: width, height: height))
        NSGraphicsContext.restoreGraphicsState()
        return rep.representation(using: .png, properties: [:])
    }
}

let app = NSApplication.shared
app.setActivationPolicy(.prohibited)
// Keep rendering promptly while another app is in front.
let activity = ProcessInfo.processInfo.beginActivity(options: [.userInitiated, .latencyCritical], reason: "Rendering issue pages")
let renderer = Renderer()

Thread.detachNewThread {
    let decoder = JSONDecoder()
    while let line = readLine(strippingNewline: true) {
        guard let job = try? decoder.decode(Job.self, from: Data(line.utf8)) else { continue }
        DispatchQueue.main.async { renderer.submit(job) }
    }
    exit(0) // rex-linear quit
}

app.run()
