// Open a URL in a new window of the default browser. The window opens behind the
// previously frontmost app and is raised only if login has not finished after
// --raise-after seconds, i.e. when it waits for user input. When the window reaches kubelogin's callback
// (localhost:8000, optionally only at --callback-path), or the callback listener exits, re-activate the previous app and
// close the window. Chromium-family browsers and Safari are scriptable.
// Anything else (Firefox) is just opened and cannot be closed afterwards.
// Also posts a distributed notification (`loginOpenedNotification`) so any listening
// app can show which command needed the login.
import AppKit
import ArgumentParser
import Foundation

@main
struct OidcBrowser: ParsableCommand {
    static let configuration = CommandConfiguration(
        commandName: "oidc-browser",
        abstract: "Open an OIDC login URL in a closable browser window."
    )

    @Argument(help: "URL to open.")
    var url: String?

    @Option(help: "Port of the callback listener to wait for.")
    var port: UInt16 = 8000

    @Option(help: "Path the callback URL must have, e.g. /login-callback. Default: any path on --port.")
    var callbackPath: String?

    @Option(help: "Seconds to keep the login window in the background before raising it.")
    var raiseAfter: Double = 3

    @Option(help: .hidden) var watchBundle: String?
    @Option(help: .hidden) var watchWindow: Int?
    @Option(help: .hidden) var watchPrevPid: Int32?

    func validate() throws {
        if watchBundle == nil, url == nil { throw ValidationError("Missing URL.") }
        if let b = watchBundle, !isValidBundleID(b) { throw ValidationError("Invalid bundle ID: \(b)") }
    }

    func run() throws {
        if let bundle = watchBundle, let window = watchWindow {
            watch(bundle: bundle, window: window)
            return
        }
        try open(url!)
    }

    private func open(_ urlString: String) throws {
        guard let url = URL(string: urlString) else { throw ValidationError("Invalid URL: \(urlString)") }
        let requester = getppid()  // kubelogin
        let bundle = defaultBrowserBundleID()
        let prev = NSWorkspace.shared.frontmostApplication
        var result: NSAppleEventDescriptor?
        if let script = openScript(bundle: bundle, url: urlString) {
            do {
                result = try runAppleScript(script)
            } catch {
                // Usually Automation permission denied. Open without window control.
                FileHandle.standardError.write(Data("oidc-browser: \(error)\n".utf8))
            }
        }
        guard let result else {
            NSWorkspace.shared.open(url)
            postLoginOpened(requesterPID: requester, bounds: nil)
            return
        }
        let window = Int(result.atIndex(1)?.int32Value ?? 0)
        let bounds = result.atIndex(2).map { list in
            (1...max(list.numberOfItems, 1)).compactMap { list.atIndex($0).map { Int($0.int32Value) } }
        }
        // The browser activates itself on new windows. Hand focus back so the window waits behind.
        if let prev, prev.bundleIdentifier?.lowercased() != bundle { prev.activate() }
        postLoginOpened(requesterPID: requester, bounds: bounds)
        try spawnWatcher(bundle: bundle, window: window, prevPid: prev?.processIdentifier)
    }

    /// Runs in a detached child: raises the window if login needs user input, waits until
    /// the window reaches the callback or the listener goes away, then restores focus and
    /// closes the window.
    private func watch(bundle: String, window: Int) {
        let start = Date()
        let tabsScript = "tell application id \"\(bundle)\" to get URL of every tab of window id \(window)"
        let raiseScript = "tell application id \"\(bundle)\"\nset index of window id \(window) to 1\nactivate\nend tell"
        var raised = false
        while true {
            if !raised, Date().timeIntervalSince(start) > raiseAfter {
                raised = true
                _ = try? runAppleScript(raiseScript)
            }
            if let urls = try? runAppleScript(tabsScript), stringList(urls).contains(where: { isCallback($0, port: port, path: callbackPath) }) {
                break
            }
            if Date().timeIntervalSince(start) > 2, !isListening(port: port) { break }
            Thread.sleep(forTimeInterval: 0.25)
        }
        if let pid = watchPrevPid, let app = NSRunningApplication(processIdentifier: pid) {
            app.activate()
        }
        _ = try? runAppleScript("tell application id \"\(bundle)\" to close (window id \(window))")
    }

    private func defaultBrowserBundleID() -> String {
        let app = NSWorkspace.shared.urlForApplication(toOpen: URL(string: "https:")!)
        return app.flatMap { Bundle(url: $0)?.bundleIdentifier }?.lowercased() ?? "com.apple.safari"
    }

    private func openScript(bundle: String, url: String) -> String? {
        guard isValidBundleID(bundle) else { return nil }
        let quoted = appleScriptString(url)
        let chromium = ["com.google.chrome", "com.brave.browser", "com.microsoft.edgemac"]
        let chromiumExact = ["org.chromium.chromium", "company.thebrowser.browser",
                             "com.vivaldi.vivaldi", "com.operasoftware.opera"]
        if bundle == "com.apple.safari" {
            return """
                tell application id "\(bundle)"
                  make new document with properties {URL:\(quoted)}
                  set w to front window
                  set b to {}
                  try
                    set b to bounds of w
                  end try
                  return {id of w, b}
                end tell
                """
        }
        if chromiumExact.contains(bundle) || chromium.contains(where: bundle.hasPrefix) {
            return """
                tell application id "\(bundle)"
                  set w to make new window
                  set URL of active tab of w to \(quoted)
                  set b to {}
                  try
                    set b to bounds of w
                  end try
                  return {id of w, b}
                end tell
                """
        }
        return nil
    }

    private func spawnWatcher(bundle: String, window: Int, prevPid: pid_t?) throws {
        var args = [CommandLine.arguments[0], "--port", String(port), "--raise-after", String(raiseAfter),
                    "--watch-bundle", bundle, "--watch-window", String(window)]
        if let callbackPath { args += ["--callback-path", callbackPath] }
        if let prevPid { args += ["--watch-prev-pid", String(prevPid)] }

        var actions: posix_spawn_file_actions_t?
        posix_spawn_file_actions_init(&actions)
        defer { posix_spawn_file_actions_destroy(&actions) }
        for fd: Int32 in 0...2 {
            posix_spawn_file_actions_addopen(&actions, fd, "/dev/null", fd == 0 ? O_RDONLY : O_WRONLY, 0)
        }
        var attr: posix_spawnattr_t?
        posix_spawnattr_init(&attr)
        defer { posix_spawnattr_destroy(&attr) }
        posix_spawnattr_setflags(&attr, Int16(POSIX_SPAWN_SETSID))

        let cargs = args.map { strdup($0) } + [nil]
        defer { cargs.forEach { free($0) } }
        var pid: pid_t = 0
        let rc = posix_spawn(&pid, Bundle.main.executablePath ?? args[0], &actions, &attr, cargs, environ)
        if rc != 0 { throw RuntimeError("posix_spawn failed: \(String(cString: strerror(rc)))") }
    }
}

struct RuntimeError: Error, CustomStringConvertible {
    let description: String
    init(_ description: String) { self.description = description }
}

/// Bundle IDs are interpolated into AppleScript unquoted, so allow only `[a-z0-9.-]`.
func isValidBundleID(_ s: String) -> Bool {
    !s.isEmpty && s.unicodeScalars.allSatisfy { ("a"..."z").contains($0) || ("0"..."9").contains($0) || $0 == "." || $0 == "-" }
}

func appleScriptString(_ s: String) -> String {
    "\"" + s.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"") + "\""
}

/// Flattens an AppleScript list (or single value) of strings.
func stringList(_ d: NSAppleEventDescriptor) -> [String] {
    guard d.descriptorType == typeAEList else { return d.stringValue.map { [$0] } ?? [] }
    return (0..<d.numberOfItems).compactMap { d.atIndex($0 + 1)?.stringValue }
}

/// True when `url` is kubelogin's redirect target, i.e. the browser has delivered the code.
/// With `path`, the URL path must also match it.
func isCallback(_ url: String, port: UInt16, path: String? = nil) -> Bool {
    guard let c = URLComponents(string: url), c.scheme == "http", c.port == Int(port) else { return false }
    if let path, c.path != path { return false }
    return c.host == "localhost" || c.host == "127.0.0.1"
}

func runAppleScript(_ source: String) throws -> NSAppleEventDescriptor {
    var error: NSDictionary?
    guard let result = NSAppleScript(source: source)?.executeAndReturnError(&error) else {
        throw RuntimeError("AppleScript failed: \(error?[NSAppleScript.errorMessage] ?? "unknown error")")
    }
    return result
}

/// Posted after the login window opens. All userInfo values are strings:
/// - `requesterPID`: decimal PID of the process that ran oidc-browser (kubelogin).
/// - `frame`: optional `"x,y,w,h"` of the browser window, CG global coordinates
///   (top-left origin). Omitted when the browser cannot report its bounds.
let loginOpenedNotification = Notification.Name("ai.sunstoneinstitute.oidc-browser.login-opened")

func loginOpenedUserInfo(requesterPID: pid_t, bounds: [Int]?) -> [String: String] {
    var info = ["requesterPID": String(requesterPID)]
    if let b = bounds, b.count == 4, b[2] > b[0], b[3] > b[1] {
        info["frame"] = "\(b[0]),\(b[1]),\(b[2] - b[0]),\(b[3] - b[1])"
    }
    return info
}

func postLoginOpened(requesterPID: pid_t, bounds: [Int]?) {
    DistributedNotificationCenter.default().postNotificationName(
        loginOpenedNotification,
        object: nil,
        userInfo: loginOpenedUserInfo(requesterPID: requesterPID, bounds: bounds),
        deliverImmediately: true
    )
}

func isListening(port: UInt16) -> Bool {
    let fd = socket(AF_INET, SOCK_STREAM, 0)
    guard fd >= 0 else { return false }
    defer { close(fd) }
    var addr = sockaddr_in()
    addr.sin_family = sa_family_t(AF_INET)
    addr.sin_port = port.bigEndian
    addr.sin_addr.s_addr = inet_addr("127.0.0.1")
    return withUnsafePointer(to: &addr) {
        $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
            connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == 0
        }
    }
}
