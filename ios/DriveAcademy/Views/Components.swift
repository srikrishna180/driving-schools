import SwiftUI

/// Money, the way the rest of the product writes it.
func money(_ amount: Double) -> String {
    amount.formatted(.currency(code: "AUD").precision(.fractionLength(2)))
}

/// One lesson in a list.
///
/// The time first and large: scanning a day's work is reading times, not
/// names. The whole row is one accessibility element with a sentence for a
/// label, because VoiceOver reading "10:00 AM – 11:00 AM, Jordan Reilly,
/// Confirmed" as three separate stops is three swipes to learn one thing.
struct LessonRow: View {
    let lesson: Lesson
    /// Today's list is all one day, so repeating the date on every row is
    /// noise. The searchable list spans months and needs it.
    var showsDate = false

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                if showsDate {
                    Text(lesson.dateLabel)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Text(lesson.timeLabel)
                    .font(.headline)
                Text(lesson.clientName)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                if !lesson.serviceAddress.isEmpty {
                    Label(lesson.serviceAddress, systemImage: "mappin.and.ellipse")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 0)
            StatusBadge(state: lesson.state)
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(spoken)
    }

    private var spoken: String {
        var parts = [lesson.timeLabel.replacingOccurrences(of: "–", with: "to"),
                     "with \(lesson.clientName)"]
        if showsDate { parts.insert(lesson.dateLabel, at: 0) }
        parts.append(lesson.state.label)
        if !lesson.serviceAddress.isEmpty { parts.append("at \(lesson.serviceAddress)") }
        return parts.joined(separator: ", ")
    }
}

/// The lesson's state, as a shape and a colour and a word — never a colour
/// alone, which says nothing to anybody who cannot tell these two apart.
struct StatusBadge: View {
    let state: LessonState
    /// On the detail screen the status IS the content, and the row stacks
    /// at the larger sizes so there is room for the word. In a list row
    /// there is not.
    var alwaysShowsLabel = false
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        // At the accessibility sizes the badge would push a row's text to
        // one word a line, so there it drops to the symbol and the word is
        // left to VoiceOver.
        Group {
            if typeSize.isAccessibilitySize && !alwaysShowsLabel {
                Image(systemName: state.symbol)
            } else {
                Label(state.label, systemImage: state.symbol)
                    .labelStyle(.titleAndIcon)
                    .font(.caption.weight(.medium))
            }
        }
        .foregroundStyle(tint)
        .accessibilityLabel(state.label)
    }

    private var tint: Color {
        switch state {
        case .confirmed: .accentColor
        case .completed: .green
        case .cancelled: .secondary
        case .noShow: .orange
        case .other: .secondary
        }
    }
}

/// The empty state every list needs.
///
/// ContentUnavailableView rather than a centred Text: it is the system's
/// own layout, so it is positioned, sized and spoken the way every other
/// empty list on the phone is.
struct Nothing: View {
    let title: String
    let symbol: String
    let detail: String

    var body: some View {
        ContentUnavailableView {
            Label(title, systemImage: symbol)
        } description: {
            Text(detail)
        }
    }
}

/// Shows an API failure as an alert, and signs out on a 401 so one expired
/// token does not leave three screens each reporting it separately.
struct FailureAlert: ViewModifier {
    @Environment(Session.self) private var session
    @Binding var failure: APIError?

    func body(content: Content) -> some View {
        content.alert("Something went wrong",
                      isPresented: .init(get: { failure != nil },
                                         set: { if !$0 { failure = nil } })) {
            Button("OK") {
                if case .signedOut = failure { session.sessionEnded() }
                failure = nil
            }
        } message: {
            Text(failure?.errorDescription ?? "")
        }
    }
}

extension View {
    func failureAlert(_ failure: Binding<APIError?>) -> some View {
        modifier(FailureAlert(failure: failure))
    }
}

/// Turns anything thrown into the alert's shape.
func asAPIError(_ error: Error) -> APIError {
    (error as? APIError) ?? .message(error.localizedDescription)
}
