import SwiftUI

/// One learner and their history, which is the point of the screen: on a
/// return visit whoever is teaching them sees what happened last time.
struct LearnerDetailView: View {
    let learnerID: String
    let placeholder: Learner

    @Environment(Session.self) private var session
    @Environment(\.openURL) private var openURL

    @State private var detail: LearnerDetail?
    @State private var failure: APIError?

    var body: some View {
        List {
            Section {
                if !placeholder.email.isEmpty {
                    LabeledContent("Email", value: placeholder.email)
                        .textSelection(.enabled)
                }
                if !placeholder.phone.isEmpty {
                    Button {
                        let digits = placeholder.phone.filter { $0.isNumber || $0 == "+" }
                        if let url = URL(string: "tel:\(digits)") { openURL(url) }
                    } label: {
                        LabeledContent("Phone", value: placeholder.phone)
                    }
                    .accessibilityLabel("Call \(placeholder.name) on \(placeholder.phone)")
                }
                if !placeholder.address.isEmpty {
                    LabeledContent("Address", value: placeholder.address)
                }
                if let detail {
                    LabeledContent("Credit", value: money(detail.credit))
                    // Lessons taught, not rows in the past list — that
                    // count includes the ones they cancelled and the ones
                    // they did not turn up to, and "5 lessons taken" when
                    // two never ran is a figure somebody quotes back at you.
                    LabeledContent("Lessons taken", value: "\(detail.taken)")
                }
                if placeholder.guest {
                    Label("Booked as a guest — no account, so they manage their lesson through the link they were emailed.",
                          systemImage: "person.crop.circle.badge.questionmark")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
            }

            if let detail {
                if !detail.upcoming.isEmpty {
                    Section("Coming up") {
                        ForEach(detail.upcoming) { lesson in
                            LessonRow(lesson: lesson, showsDate: true)
                        }
                    }
                }
                if detail.past.isEmpty {
                    Section("History") {
                        Text("No lessons yet.").foregroundStyle(.secondary)
                    }
                } else {
                    Section("History") {
                        ForEach(detail.past) { lesson in
                            LessonRow(lesson: lesson, showsDate: true)
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle(placeholder.name)
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await load() }
        .task { await load() }
        .failureAlert($failure)
    }

    private func load() async {
        do {
            detail = try await session.api.learner(id: learnerID)
        } catch {
            failure = asAPIError(error)
        }
    }
}
