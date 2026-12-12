import SwiftUI

/// The owner's learner list. The tab is not built at all for an instructor
/// — see RootView — and the server answers 404 for them regardless.
struct LearnersView: View {
    @Environment(Session.self) private var session

    @State private var learners: [Learner] = []
    @State private var query = ""
    @State private var loaded = false
    @State private var failure: APIError?

    var body: some View {
        List {
            ForEach(learners) { learner in
                NavigationLink(value: learner) {
                    LearnerRow(learner: learner)
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Learners")
        .navigationDestination(for: Learner.self) { learner in
            LearnerDetailView(learnerID: learner.id, placeholder: learner)
        }
        .searchable(text: $query, prompt: "Name, email or phone")
        .overlay {
            if learners.isEmpty && loaded {
                if query.isEmpty {
                    Nothing(title: "No learners yet",
                            symbol: "person.2",
                            detail: "Anybody who books a lesson appears here.")
                } else {
                    Nothing(title: "No matches",
                            symbol: "magnifyingglass",
                            detail: "Nobody matches “\(query)”.")
                }
            }
        }
        .refreshable { await load() }
        .task(id: query) {
            try? await Task.sleep(for: .milliseconds(query.isEmpty ? 0 : 300))
            guard !Task.isCancelled else { return }
            await load()
        }
        .failureAlert($failure)
    }

    private func load() async {
        do {
            learners = try await session.api.learners(query: query).clients
        } catch {
            failure = asAPIError(error)
        }
        loaded = true
    }
}

struct LearnerRow: View {
    let learner: Learner

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack {
                Text(learner.name).font(.headline)
                if learner.guest {
                    // A client row with nobody behind it: no account, and
                    // reachable only through the link they were emailed.
                    // Staff need to know before they tell them to log in.
                    Text("Guest")
                        .font(.caption2.weight(.semibold))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(.fill.tertiary, in: .capsule)
                }
            }
            if !learner.email.isEmpty {
                Text(learner.email).font(.subheadline).foregroundStyle(.secondary)
            }
            HStack(spacing: 10) {
                Text("\(learner.bookings) \(learner.bookings == 1 ? "lesson" : "lessons")")
                if learner.credit > 0 {
                    Text("\(money(learner.credit)) credit")
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}
