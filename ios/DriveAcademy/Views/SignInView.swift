import SwiftUI

struct SignInView: View {
    @Environment(Session.self) private var session

    @State private var email = ""
    @State private var password = ""
    @State private var busy = false
    @State private var failure: String?
    @FocusState private var field: Field?

    private enum Field { case email, password }

    private var canSubmit: Bool {
        !busy && !email.trimmingCharacters(in: .whitespaces).isEmpty && !password.isEmpty
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Email", text: $email)
                        .textContentType(.emailAddress)
                        .keyboardType(.emailAddress)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($field, equals: .email)
                        .submitLabel(.next)
                        .onSubmit { field = .password }

                    SecureField("Password", text: $password)
                        .textContentType(.password)
                        .focused($field, equals: .password)
                        .submitLabel(.go)
                        .onSubmit { if canSubmit { signIn() } }
                } header: {
                    Text("Drive Academy")
                } footer: {
                    // Says who the app is for before somebody types a
                    // password it will refuse. The server refuses a
                    // learner outright; there is no reason to let them
                    // find that out the slow way.
                    Text("For the school's instructors and owner.")
                }

                Section {
                    Button {
                        signIn()
                    } label: {
                        HStack {
                            Spacer()
                            if busy {
                                ProgressView()
                            } else {
                                Text("Sign in").fontWeight(.semibold)
                            }
                            Spacer()
                        }
                    }
                    .disabled(!canSubmit)
                }

                ServerSection()

                if let failure {
                    Section {
                        Label(failure, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.red)
                            // Read out as one phrase, and announced when it
                            // appears rather than waiting for the person to
                            // find it.
                            .accessibilityAddTraits(.isStaticText)
                    }
                }
            }
            .navigationTitle("Sign in")
            .onAppear { field = .email }
        }
    }

    private func signIn() {
        busy = true
        failure = nil
        Task {
            do {
                try await session.signIn(
                    email: email.trimmingCharacters(in: .whitespaces),
                    password: password)
            } catch {
                // Whatever the server said. It is careful to say the same
                // thing for an unknown address as for a wrong password, so
                // repeating it verbatim keeps that property.
                failure = (error as? APIError)?.errorDescription
                    ?? error.localizedDescription
                password = ""
                field = .password
            }
            busy = false
        }
    }
}
