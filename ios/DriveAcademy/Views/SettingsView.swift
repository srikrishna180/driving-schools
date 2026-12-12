import SwiftUI

struct SettingsView: View {
    @Environment(Session.self) private var session

    @State private var confirmingSignOut = false

    var body: some View {
        List {
            if let user = session.user {
                Section("Signed in") {
                    LabeledContent("Name", value: user.name)
                    LabeledContent("Email", value: user.email)
                    LabeledContent("Role", value: user.isOwner ? "Owner" : "Instructor")
                }
            }

            ServerSection()

            Section {
                Button("Sign out", role: .destructive) { confirmingSignOut = true }
            } footer: {
                Text("Signing out revokes this phone's access on the server, so a lost phone stops working straight away.")
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Settings")
        .confirmationDialog("Sign out of Drive Academy?",
                            isPresented: $confirmingSignOut,
                            titleVisibility: .visible) {
            Button("Sign out", role: .destructive) {
                Task { await session.signOut() }
            }
            Button("Stay signed in", role: .cancel) {}
        } message: {
            Text("You'll need your password to get back in.")
        }
    }
}
