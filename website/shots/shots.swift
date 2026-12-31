// Takes the pictures of the user guide: starts the app's pages on the demo
// folder, uses them as tour.js says, and saves what the system's web view
// draws, cut to the part each picture is about. The web view is in a window
// that never shows and never comes to the front.
//
//   swift website/shots/shots.swift BRR-GUI FOLDER OUT [NAME...]
//
// BRR-GUI is the app's program, FOLDER the folder that demo.sh filled, OUT
// where the pictures go (wiki/images). With names, only those pictures are
// taken. `mise run docs:shots` does all of it.
import AppKit
import WebKit

let args = CommandLine.arguments
guard args.count >= 4 else {
    fputs("usage: shots.swift BRR-GUI FOLDER OUT [NAME...]\n", stderr)
    exit(2)
}
let program = args[1], folder = args[2], out = args[3]
let only = Set(args.dropFirst(4))
let home = folder + "/home", state = folder + "/state"
let port = 5187
let here = URL(fileURLWithPath: #filePath).deletingLastPathComponent()

// The app starts as new: no rules, no window layout, light, in English.
try? FileManager.default.removeItem(atPath: state)
try FileManager.default.createDirectory(atPath: state, withIntermediateDirectories: true)
try #"{"mode":"classic","theme":"light","language":"en"}"#.write(toFile: state + "/settings.json", atomically: true, encoding: .utf8)
try FileManager.default.createDirectory(atPath: out, withIntermediateDirectories: true)

// Its pages, served to this machine alone. The address it prints holds the
// token of the run; the home folder is the demo's, so nothing else is listed.
let server = Process()

func fail(_ why: String) -> Never {
    fputs("shots: \(why)\n", stderr)
    if server.isRunning { server.terminate() }
    exit(1)
}

/// What went wrong, in the words of the page's script where it was one.
func reason(_ error: Error) -> String {
    (error as NSError).userInfo["WKJavaScriptExceptionMessage"] as? String ?? error.localizedDescription
}

server.executableURL = URL(fileURLWithPath: program)
server.arguments = ["--serve", "127.0.0.1:\(port)", home + "/Pictures/Lisbon"]
var environment = ProcessInfo.processInfo.environment
environment["HOME"] = home
environment["BRR_STATE_DIR"] = state
server.environment = environment
let said = Pipe()
server.standardError = said
try server.run()
atexit { if server.isRunning { server.terminate() } }

var printed = ""
while !printed.contains("\n") {
    let more = said.fileHandleForReading.availableData
    if more.isEmpty { fail("the app said no address: \(printed)") }
    printed += String(decoding: more, as: UTF8.self)
}
guard let found = printed.range(of: #"http://\S+"#, options: .regularExpression) else { fail("the app said no address: \(printed)") }
let address = String(printed[found])
let base = "http://127.0.0.1:\(port)"

@MainActor
final class Tour: NSObject, WKNavigationDelegate {
    let view: WKWebView
    let window: NSWindow
    private var asked: WKNavigation?
    private var arrived: CheckedContinuation<Void, Error>?

    init(script: String) {
        let setup = WKWebViewConfiguration()
        setup.websiteDataStore = .nonPersistent() // the cookie of the run is kept nowhere
        setup.userContentController.addUserScript(WKUserScript(source: script, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        view = WKWebView(frame: NSRect(x: 0, y: 0, width: 1280, height: 800), configuration: setup)
        window = NSWindow(contentRect: view.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.contentView = view
        super.init()
        view.navigationDelegate = self
    }

    func size(_ width: Double, _ height: Double) {
        let size = NSSize(width: width, height: height)
        window.setContentSize(size)
        view.frame = NSRect(origin: .zero, size: size)
    }

    /// Opens an address and waits for its page. A page that moves on by itself is not waited for.
    func open(_ address: String) async throws {
        try await withCheckedThrowingContinuation { (waiting: CheckedContinuation<Void, Error>) in
            arrived = waiting
            asked = view.load(URLRequest(url: URL(string: address)!))
        }
    }

    func js(_ body: String, _ values: [String: Any] = [:]) async throws -> Any? {
        try await view.callAsyncJavaScript(body, arguments: values, in: nil, contentWorld: .page)
    }

    func picture(_ part: NSRect, to path: String) async throws -> String {
        let cut = WKSnapshotConfiguration()
        cut.rect = part
        let image = try await view.takeSnapshot(configuration: cut)
        guard let pixels = image.cgImage(forProposedRect: nil, context: nil, hints: nil),
              let png = NSBitmapImageRep(cgImage: pixels).representation(using: .png, properties: [:]) else {
            throw NSError(domain: "shots", code: 1, userInfo: [NSLocalizedDescriptionKey: "the web view gave no picture"])
        }
        try png.write(to: URL(fileURLWithPath: path))
        return "\(pixels.width) x \(pixels.height) px, \(png.count / 1024) KB"
    }

    private func end(_ navigation: WKNavigation?, _ error: Error?) {
        guard navigation == asked, let waiting = arrived else { return }
        arrived = nil
        if let error { waiting.resume(throwing: error) } else { waiting.resume() }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { end(navigation, nil) }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { end(navigation, error) }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { end(navigation, error) }
}

let app = NSApplication.shared
app.setActivationPolicy(.accessory) // no Dock icon, and it never comes to the front

Task { @MainActor in
    do {
        let steps = try String(contentsOf: here.appendingPathComponent("tour.js"), encoding: .utf8)
        let tour = Tour(script: "window.tourHome = \(String(reflecting: home));\n" + steps)
        try await tour.open(address) // the token becomes the cookie of the run
        try await tour.open(base + "/modes/classic/")
        guard let shots = try await tour.js("return tour.list()") as? [[String: Any]] else { fail("tour.js lists no pictures") }
        for name in only where !shots.contains(where: { $0["name"] as? String == name }) { fail("tour.js has no picture called \(name)") }
        for (index, shot) in shots.enumerated() {
            guard let name = shot["name"] as? String, let width = shot["width"] as? Double, let height = shot["height"] as? Double else { fail("picture \(index) of tour.js lacks a name or a size") }
            if !only.isEmpty && !only.contains(name) { continue }
            let file = out + "/" + name + ".png"
            do {
                tour.size(width, height)
                guard let page = try await tour.js("return await tour.prepare(index)", ["index": index]) as? String else { fail("\(name): no page to open") }
                try await tour.open(base + page)
                guard let part = try await tour.js("return await tour.stage(index)", ["index": index]) as? [Double], part.count == 4 else { fail("\(name): no part of the page to keep") }
                print("\(name).png: " + (try await tour.picture(NSRect(x: part[0], y: part[1], width: part[2], height: part[3]), to: file)))
            } catch {
                // A picture that needs what this machine may lack, such as an AI model that is set up, is left as it was.
                guard shot["optional"] as? Bool == true, FileManager.default.fileExists(atPath: file) else { fail("\(name): \(reason(error))") }
                print("\(name).png: kept as it was (\(reason(error)))")
                try await tour.open(base + "/modes/classic/")
            }
        }
        server.terminate()
        exit(0)
    } catch {
        fail(reason(error))
    }
}
DispatchQueue.main.asyncAfter(deadline: .now() + 600) { fail("gave up after ten minutes") }
app.run()
