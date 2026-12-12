import SwiftUI

/// One lesson, and what can be done to it.
///
/// Opened with the row the list already had, so the screen is drawn before
/// the request lands — pushing onto a spinner, when the useful half of the
/// content is already in hand, is a worse screen.
struct LessonDetailView: View {
    let lessonID: String
    let placeholder: Lesson
    /// Called after an action lands, so whatever pushed this screen can
    /// reload its own list and its counters.
    let changed: () -> Void

    @Environment(Session.self) private var session
    @Environment(\.openURL) private var openURL

    @State private var lesson: Lesson?
    @State private var pending: LessonAction?
    @State private var working = false
    @State private var failure: APIError?

    private var shown: Lesson { lesson ?? placeholder }

    var body: some View {
        List {
            Section {
                LabeledContent("When") {
                    VStack(alignment: .trailing) {
                        Text(shown.dateLabel)
                        Text(shown.timeLabel).foregroundStyle(.secondary)
                    }
                }
                LabeledContent("Status") {
                    StatusBadge(state: shown.state, alwaysShowsLabel: true)
                }
                LabeledContent("Price", value: money(shown.price))
                if !shown.transmission.isEmpty {
                    // Which gearbox was booked decides which car the
                    // instructor brings, so it is not a detail.
                    LabeledContent("Car", value: shown.transmission)
                }
                LabeledContent("Instructor", value: shown.instructorName)
            }

            Section("Learner") {
                LabeledContent("Name", value: shown.clientName)
                if let phone = shown.clientPhone, !phone.isEmpty {
                    // Tappable, because the single most common reason to
                    // open this screen is being outside the wrong house.
                    Button {
                        call(phone)
                    } label: {
                        LabeledContent("Phone", value: phone)
                    }
                    .accessibilityLabel("Call \(shown.clientName) on \(phone)")
                }
                if let email = shown.clientEmail, !email.isEmpty {
                    LabeledContent("Email", value: email)
                        .textSelection(.enabled)
                }
            }

            if !shown.serviceAddress.isEmpty {
                Section("Pick-up") {
                    Button {
                        showOnMap(shown.serviceAddress)
                    } label: {
                        Label(shown.serviceAddress, systemImage: "map")
                            .multilineTextAlignment(.leading)
                    }
                    .accessibilityLabel("Show \(shown.serviceAddress) on the map")
                }
            }

            if shown.mine && shown.state.isOpen {
                Section {
                    ForEach(LessonAction.allCases) { action in
                        Button(role: action.isDestructive ? .destructive : nil) {
                            pending = action
                        } label: {
                            Label(action.title, systemImage: action.symbol)
                        }
                    }
                } header: {
                    Text("Record what happened")
                } footer: {
                    // None of these can be taken back from here, and two of
                    // them move money. Saying so once, under the buttons,
                    // is better than a second confirmation on each.
                    Text("Cancelling emails the learner and settles the money according to the school's policy. It can't be undone from the app.")
                }
                .disabled(working)
            } else if !shown.mine {
                Section {
                    Label("This is a colleague's lesson.", systemImage: "lock")
                        .foregroundStyle(.secondary)
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle(shown.clientName)
        .navigationBarTitleDisplayMode(.inline)
        .overlay {
            if working { ProgressView().controlSize(.large) }
        }
        .confirmationDialog(pending?.title ?? "",
                            isPresented: .init(get: { pending != nil },
                                               set: { if !$0 { pending = nil } }),
                            titleVisibility: .visible,
                            presenting: pending) { action in
            Button(action.title, role: action.isDestructive ? .destructive : nil) {
                apply(action)
            }
            Button("Keep it as it is", role: .cancel) {}
        } message: { action in
            Text(action.consequence)
        }
        .refreshable { await load() }
        .task { await load() }
        .failureAlert($failure)
    }

    private func load() async {
        do {
            lesson = try await session.api.lesson(id: lessonID)
        } catch {
            failure = asAPIError(error)
        }
    }

    private func apply(_ action: LessonAction) {
        working = true
        Task {
            do {
                try await session.api.perform(action, on: lessonID)
                await load()
                changed()
            } catch {
                failure = asAPIError(error)
            }
            working = false
        }
    }

    private func call(_ number: String) {
        let digits = number.filter { $0.isNumber || $0 == "+" }
        if let url = URL(string: "tel:\(digits)") { openURL(url) }
    }

    private func showOnMap(_ address: String) {
        let escaped = address.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? ""
        if let url = URL(string: "maps://?q=\(escaped)") { openURL(url) }
    }
}
