import Foundation
import Observation

/// Who is signed in, where the server is, and the only place the token is
/// read or written.
///
/// Every screen asks this object for an `API` rather than building one, so
/// there is one answer to "which server" and one answer to "which token" —
/// and signing out is one call rather than a cleanup each screen has to
/// remember.
@MainActor
@Observable
final class Session {
    enum State: Equatable {
        /// A token was found on disk and is being checked. Shown as a
        /// spinner rather than the sign-in screen: flashing a login form
        /// at somebody who is already signed in is the worse mistake.
        case checking
        case signedOut
        case signedIn(StaffUser)
    }

    private(set) var state: State = .checking

    /// The server address, editable on the Settings screen. Persisted, so a
    /// developer points it at their laptop once.
    var serverAddress: String {
        didSet { UserDefaults.standard.set(serverAddress, forKey: Self.addressKey) }
    }

    private static let addressKey = "serverAddress"

    init() {
        let configured = Bundle.main.object(forInfoDictionaryKey: "APIBaseURL") as? String
        serverAddress = UserDefaults.standard.string(forKey: Self.addressKey)
            ?? configured
            ?? "http://localhost:5173"
    }

    private var token: String? { Keychain.read() }

    var api: API {
        API(baseURL: URL(string: serverAddress) ?? URL(string: "http://localhost:5173")!,
            token: token)
    }

    /// Checks the stored token on launch. A token that has been revoked —
    /// because the password changed, or the person was removed from the
    /// team — fails here, which is the whole reason this runs at all.
    func restore() async {
        guard token != nil else {
            state = .signedOut
            return
        }
        do {
            state = .signedIn(try await api.me())
        } catch APIError.signedOut {
            Keychain.delete()
            state = .signedOut
        } catch {
            // A server that cannot be reached is not a session that has
            // ended. Keep the token and let the screens report the
            // failure, rather than signing somebody out because their
            // train went into a tunnel.
            state = .signedOut
        }
    }

    func signIn(email: String, password: String) async throws {
        let result = try await api.signIn(email: email, password: password)
        Keychain.write(result.token)
        state = .signedIn(result.user)
    }

    func signOut() async {
        await api.signOut()
        Keychain.delete()
        state = .signedOut
    }

    /// Called when any screen is told the session has ended, so one 401
    /// lands everybody on the sign-in screen instead of each screen showing
    /// its own stale error.
    func sessionEnded() {
        Keychain.delete()
        state = .signedOut
    }

    var user: StaffUser? {
        if case .signedIn(let user) = state { return user }
        return nil
    }
}
