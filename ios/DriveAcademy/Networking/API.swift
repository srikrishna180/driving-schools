import Foundation

/// A failure the person should read, rather than a stack trace.
///
/// The server already writes these sentences — a refusal to cancel says why
/// — so the app shows what it was told instead of inventing wording of its
/// own. `signedOut` is separate because it is the one failure with an
/// action attached: the shell has to show the sign-in screen again.
enum APIError: LocalizedError, Sendable {
    case signedOut
    case message(String)
    case offline

    var errorDescription: String? {
        switch self {
        case .signedOut: "Your session has ended. Please sign in again."
        case .message(let text): text
        case .offline: "Can't reach the school's server. Check the address on the Settings tab."
        }
    }
}

/// The one shape every failure takes on the wire.
private struct APIErrorBody: Decodable { let error: String }

/// A thin typed wrapper over URLSession.
///
/// No caching layer and no generated client: there are nine endpoints, they
/// return exactly what one screen needs, and a layer between them would be
/// something else to keep in step.
struct API: Sendable {
    let baseURL: URL
    let token: String?

    func signIn(email: String, password: String) async throws -> SignInResult {
        try await send("/api/v1/session", method: "POST",
                       body: ["email": email, "password": password])
    }

    func signOut() async {
        // Best effort by design. If the network is down the token is still
        // discarded locally — refusing to sign somebody out because the
        // server did not answer would be absurd.
        _ = try? await sendDiscardingResult("/api/v1/session", method: "DELETE")
    }

    func me() async throws -> StaffUser {
        try await send("/api/v1/me")
    }

    func today() async throws -> Today {
        try await send("/api/v1/today")
    }

    func lessons(scope: String, query: String) async throws -> LessonList {
        var path = "/api/v1/bookings?scope=\(scope)"
        if !query.isEmpty {
            path += "&q=\(query.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? "")"
        }
        return try await send(path)
    }

    func lesson(id: String) async throws -> Lesson {
        try await send("/api/v1/bookings/\(escape(id))")
    }

    func perform(_ action: LessonAction, on id: String) async throws {
        _ = try await sendDiscardingResult("/api/v1/bookings/\(escape(id))/action",
                                          method: "POST",
                                          body: ["intent": action.rawValue])
    }

    func learners(query: String) async throws -> LearnerList {
        var path = "/api/v1/clients"
        if !query.isEmpty {
            path += "?q=\(query.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? "")"
        }
        return try await send(path)
    }

    func learner(id: String) async throws -> LearnerDetail {
        try await send("/api/v1/clients/\(escape(id))")
    }

    // MARK: - plumbing

    private func escape(_ component: String) -> String {
        component.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? component
    }

    private func send<T: Decodable>(_ path: String, method: String = "GET",
                                    body: [String: String]? = nil) async throws -> T {
        let data = try await sendDiscardingResult(path, method: method, body: body)
        do {
            return try JSONDecoder().decode(T.self, from: data)
        } catch {
            throw APIError.message("The server sent something this app didn't understand.")
        }
    }

    @discardableResult
    private func sendDiscardingResult(_ path: String, method: String = "GET",
                                      body: [String: String]? = nil) async throws -> Data {
        guard let url = URL(string: path, relativeTo: baseURL) else {
            throw APIError.offline
        }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.timeoutInterval = 20
        if let token {
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        if let body {
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try JSONEncoder().encode(body)
        }

        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await URLSession.shared.data(for: request)
        } catch {
            throw APIError.offline
        }

        guard let http = response as? HTTPURLResponse else { throw APIError.offline }

        switch http.statusCode {
        case 200..<300:
            return data
        case 401:
            // The one status with a consequence: the stored token is no
            // longer a session, so the shell signs out rather than
            // showing an error the person can do nothing about.
            throw APIError.signedOut
        default:
            // 404 on an owner-only endpoint is the server declining to
            // admit the endpoint is there. The message it sends is the
            // one to show; there is nothing useful to add.
            if let parsed = try? JSONDecoder().decode(APIErrorBody.self, from: data) {
                throw APIError.message(parsed.error)
            }
            throw APIError.message("Something went wrong (\(http.statusCode)).")
        }
    }
}
