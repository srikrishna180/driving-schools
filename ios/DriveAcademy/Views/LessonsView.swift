import SwiftUI

/// Every lesson, upcoming or past, searchable.
///
/// The search runs on the server — the same `?q=` the web list uses — so
/// one query answers for a school with four thousand lessons in it and the
/// phone never holds the list.
struct LessonsView: View {
    @Environment(Session.self) private var session

    enum Scope: String, CaseIterable, Identifiable {
        case upcoming, past
        var id: String { rawValue }
        var title: String { rawValue.capitalized }
    }

    @State private var scope: Scope = .upcoming
    @State private var lessons: [Lesson] = []
    @State private var query = ""
    @State private var loading = false
    @State private var loaded = false
    @State private var failure: APIError?

    var body: some View {
        List {
            // The scope sits in the list rather than pinned under the
            // navigation bar: a safeAreaInset there swallowed the large
            // title entirely, leaving a screen with no name on it.
            Section {
                Picker("Show", selection: $scope) {
                    ForEach(Scope.allCases) { Text($0.title).tag($0) }
                }
                .pickerStyle(.segmented)
                .listRowInsets(EdgeInsets(top: 4, leading: 0, bottom: 4, trailing: 0))
                .listRowBackground(Color.clear)
                .accessibilityLabel("Which lessons to show")
            }

            ForEach(lessons) { lesson in
                NavigationLink(value: lesson) {
                    LessonRow(lesson: lesson, showsDate: true)
                }
                // Swipe is the shortcut, not the only way: every one of
                // these is also a button on the detail screen, because a
                // hidden gesture cannot be the sole route to an action.
                .swipeActions(edge: .trailing) {
                    if lesson.mine && lesson.state.isOpen {
                        Button(role: .destructive) {
                            pending = Pending(lesson: lesson, action: .noShow)
                        } label: {
                            Label(LessonAction.noShow.title,
                                  systemImage: LessonAction.noShow.symbol)
                        }
                    }
                }
                .swipeActions(edge: .leading) {
                    if lesson.mine && lesson.state.isOpen {
                        Button {
                            pending = Pending(lesson: lesson, action: .complete)
                        } label: {
                            Label("Done", systemImage: "checkmark")
                        }
                        .tint(.green)
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Lessons")
        .navigationDestination(for: Lesson.self) { lesson in
            LessonDetailView(lessonID: lesson.id, placeholder: lesson) {
                Task { await load() }
            }
        }
        .searchable(text: $query, prompt: "Name, email or date")
        .overlay {
            if lessons.isEmpty && loaded && !loading {
                if query.isEmpty {
                    Nothing(title: scope == .upcoming ? "Nothing coming up" : "Nothing yet",
                            symbol: "calendar",
                            detail: scope == .upcoming
                                ? "New bookings appear here as learners make them."
                                : "Lessons move here once they have been and gone.")
                } else {
                    Nothing(title: "No matches",
                            symbol: "magnifyingglass",
                            detail: "Nothing \(scope.rawValue) matches “\(query)”.")
                }
            }
        }
        .confirmationDialog(pending?.action.title ?? "",
                            isPresented: .init(get: { pending != nil },
                                               set: { if !$0 { pending = nil } }),
                            titleVisibility: .visible,
                            presenting: pending) { item in
            Button(item.action.title,
                   role: item.action.isDestructive ? .destructive : nil) {
                apply(item)
            }
            Button("Keep it as it is", role: .cancel) {}
        } message: { item in
            Text("\(item.lesson.clientName), \(item.lesson.dateLabel). \(item.action.consequence)")
        }
        // A search types into the list, so the request is debounced: one
        // keystroke should not be one round trip.
        .task(id: Query(scope: scope, text: query)) {
            try? await Task.sleep(for: .milliseconds(query.isEmpty ? 0 : 300))
            guard !Task.isCancelled else { return }
            await load()
        }
        .failureAlert($failure)
    }

    /// One value, so a change to either the scope or the text restarts the
    /// task — and typing while a request is in flight cancels it.
    private struct Query: Equatable {
        let scope: Scope
        let text: String
    }

    private struct Pending: Identifiable {
        let lesson: Lesson
        let action: LessonAction
        var id: String { lesson.id + action.rawValue }
    }

    @State private var pending: Pending?

    private func load() async {
        loading = true
        do {
            lessons = try await session.api.lessons(scope: scope.rawValue, query: query).bookings
        } catch {
            failure = asAPIError(error)
        }
        loading = false
        loaded = true
    }

    private func apply(_ item: Pending) {
        Task {
            do {
                try await session.api.perform(item.action, on: item.lesson.id)
                await load()
            } catch {
                failure = asAPIError(error)
            }
        }
    }
}
