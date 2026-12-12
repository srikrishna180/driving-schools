import SwiftUI

/// Where the app looks for the school.
///
/// On the sign-in screen as well as in Settings, which is not duplication
/// but the fix for a dead end: a build pointed at the wrong server cannot
/// sign in, and Settings is behind signing in. Somebody holding a phone
/// that says "can't reach the school's server" needs the address field on
/// the screen they are already looking at.
struct ServerSection: View {
    @Environment(Session.self) private var session
    @State private var address = ""

    var body: some View {
        Section {
            TextField("http://localhost:5173", text: $address)
                .textContentType(.URL)
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .onSubmit(save)
            Button("Use this server", action: save)
                .disabled(address.trimmingCharacters(in: .whitespaces).isEmpty
                          || address == session.serverAddress)
        } header: {
            Text("Server")
        } footer: {
            Text("Point this at a development machine while you are building. Signing in again is not needed.")
        }
        .onAppear { if address.isEmpty { address = session.serverAddress } }
    }

    private func save() {
        let trimmed = address.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty else { return }
        session.serverAddress = trimmed
        address = trimmed
    }
}
