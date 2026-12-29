// Saves a picture of a whole web page, drawn by the system's web view in a
// window that never shows and never comes to the front.
//
//   swift docs/design/snapshot.swift URL OUT.png [WIDTH]
//
// For design-system.png: start the "design" and "design-app" entries of
// .claude/launch.json, then, with the address that design-app printed, token and all, as ?app=
//   swift docs/design/snapshot.swift "http://127.0.0.1:5181/docs/design/?app=http://127.0.0.1:5182/?token=TOKEN" docs/design/design-system.png
import AppKit
import WebKit

let args = CommandLine.arguments
guard args.count >= 3, let url = URL(string: args[1]) else {
    fputs("usage: snapshot.swift URL OUT.png [WIDTH]\n", stderr)
    exit(2)
}
let width = args.count > 3 ? Double(args[3]) ?? 1680 : 1680

final class Shot: NSObject, WKNavigationDelegate {
    let view: WKWebView
    let window: NSWindow
    let out: String

    init(width: Double, out: String) {
        view = WKWebView(frame: NSRect(x: 0, y: 0, width: width, height: 900))
        window = NSWindow(contentRect: view.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = view
        self.out = out
        super.init()
        view.navigationDelegate = self
    }

    func fail(_ why: String) -> Never {
        fputs("snapshot: \(why)\n", stderr)
        exit(1)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        // Give the page's scripts and frames a moment, then make the view as tall as the page.
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) {
            webView.evaluateJavaScript("document.documentElement.scrollHeight") { height, _ in
                let tall = (height as? NSNumber)?.doubleValue ?? 900
                let size = NSSize(width: webView.frame.width, height: tall)
                self.window.setContentSize(size)
                webView.frame = NSRect(origin: .zero, size: size)
                DispatchQueue.main.asyncAfter(deadline: .now() + 3) {
                    let whole = WKSnapshotConfiguration()
                    whole.rect = NSRect(origin: .zero, size: size)
                    webView.takeSnapshot(with: whole) { image, error in
                        guard let pixels = image?.cgImage(forProposedRect: nil, context: nil, hints: nil),
                              let png = NSBitmapImageRep(cgImage: pixels).representation(using: .png, properties: [:]) else {
                            self.fail(error?.localizedDescription ?? "no picture")
                        }
                        do { try png.write(to: URL(fileURLWithPath: self.out)) } catch { self.fail("\(error)") }
                        print("\(self.out): \(pixels.width) x \(pixels.height) px")
                        exit(0)
                    }
                }
            }
        }
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { fail("\(error.localizedDescription)") }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { fail("\(error.localizedDescription)") }
}

let app = NSApplication.shared
app.setActivationPolicy(.accessory) // no Dock icon, and it never comes to the front
let shot = Shot(width: width, out: args[2])
shot.view.load(URLRequest(url: url))
DispatchQueue.main.asyncAfter(deadline: .now() + 90) { shot.fail("gave up after 90 seconds") }
app.run()
