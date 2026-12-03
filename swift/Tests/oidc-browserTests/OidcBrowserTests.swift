import Testing
@testable import oidc_browser

@Suite struct LoginOpenedUserInfoTests {
    @Test func includesFrameFromBounds() {
        #expect(loginOpenedUserInfo(requesterPID: 4242, bounds: [10, 20, 810, 620])
                == ["requesterPID": "4242", "frame": "10,20,800,600"])
    }

    @Test func omitsFrameWithoutValidBounds() {
        #expect(loginOpenedUserInfo(requesterPID: 4242, bounds: nil) == ["requesterPID": "4242"])
        #expect(loginOpenedUserInfo(requesterPID: 4242, bounds: [1, 2, 3]) == ["requesterPID": "4242"])
        #expect(loginOpenedUserInfo(requesterPID: 4242, bounds: [10, 20, 10, 620]) == ["requesterPID": "4242"])
    }
}

@Suite struct IsCallbackTests {
    @Test func matchesLocalCallback() {
        #expect(isCallback("http://localhost:8000/?code=abc&state=xyz", port: 8000))
        #expect(isCallback("http://127.0.0.1:8000/", port: 8000))
    }

    @Test func rejectsOtherURLs() {
        #expect(!isCallback("https://auth.sunstoneinstitute.ai/realms/x/protocol/openid-connect/auth?redirect_uri=http%3A%2F%2Flocalhost%3A8000", port: 8000))
        #expect(!isCallback("http://localhost:8001/", port: 8000))
        #expect(!isCallback("file:///tmp/oidc-browser-notice.html", port: 8000))
    }

    @Test func requiresCallbackPathWhenGiven() {
        #expect(isCallback("http://localhost:3000/login-callback?code=a&state=b", port: 3000, path: "/login-callback"))
        #expect(!isCallback("http://localhost:3000/login", port: 3000, path: "/login-callback"))
        #expect(isCallback("http://localhost:3000/login", port: 3000))
    }
}

@Suite struct IsValidBundleIDTests {
    @Test func acceptsBrowserBundleIDs() {
        #expect(isValidBundleID("com.google.chrome"))
        #expect(isValidBundleID("com.google.chrome.canary"))
        #expect(isValidBundleID("company.thebrowser.browser"))
        #expect(isValidBundleID("org.mozilla-test.app2"))
    }

    @Test func rejectsAnythingElse() {
        #expect(!isValidBundleID(""))
        #expect(!isValidBundleID("com.google.chrome\" to do shell script \"id"))
        #expect(!isValidBundleID("com.google.chrome\nquit"))
        #expect(!isValidBundleID("Com.Google.Chrome"))
        #expect(!isValidBundleID("com.google.chromé"))
    }
}
