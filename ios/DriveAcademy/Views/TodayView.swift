import SwiftUI

/// The first screen: what am I doing today, and the three figures somebody
/// opening this at 7am actually wants.
struct TodayView: View {
    @Environment(Session.self) private var session

    @State private var today: Today?
    @State private var failure: APIError?
    @State private var loaded = false

    var body: some View {
        List {
            if let today {
                Section("At a glance") {
                    ForEach(today.stats) { stat in
                        // LabeledContent stacks the value under the label by
                        // itself at the accessibility type sizes, which a
                        // hand-built HStack would not.
                        LabeledContent {
                            Text(stat.value).font(.headline)
                        } label: {
                            Text(stat.label)
                            Text(stat.note).font(.caption).foregroundStyle(.secondary)
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityLabel("\(stat.label), \(stat.note): \(stat.value)")
                    }
                }

                if today.bookings.isEmpty {
                    Section {
                        Nothing(title: "Nothing booked today",
                                symbol: "sun.max",
                                detail: "A free day. Anything booked later shows on the Lessons tab.")
                    }
                } else {
                    Section(today.dateLabel) {
                        ForEach(today.bookings) { lesson in
                            NavigationLink(value: lesson) {
                                LessonRow(lesson: lesson)
                            }
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .navigationTitle("Today")
        .navigationDestination(for: Lesson.self) { lesson in
            LessonDetailView(lessonID: lesson.id, placeholder: lesson) {
                // A lesson whose state changed takes the counters with it.
                Task { await load() }
            }
        }
        .overlay {
            if today == nil && loaded {
                Nothing(title: "Couldn't load today",
                        symbol: "wifi.exclamationmark",
                        detail: "Pull down to try again.")
            }
        }
        .refreshable { await load() }
        .task {
            // .task, not .onAppear: it is cancelled when the screen goes
            // away, and it runs again when the tab comes back.
            if today == nil { await load() }
        }
        .failureAlert($failure)
    }

    private func load() async {
        do {
            today = try await session.api.today()
        } catch {
            failure = asAPIError(error)
        }
        loaded = true
    }
}
