import Foundation

// What the API says, as the app sees it.
//
// Times arrive as naive wall-clock strings — "2026-08-27T09:00", in the
// school's timezone, with no zone in them — and are deliberately NOT turned
// into Date here. There is nothing in the string to turn them with: a phone
// in another timezone would render every lesson at the wrong hour, which is
// the oldest bug in this product. The server sends `dateLabel` and
// `timeLabel` already formatted, and `past` already decided, because the
// server is where the school's timezone is known.

struct StaffUser: Codable, Sendable, Hashable, Identifiable {
    let id: String
    let name: String
    let email: String
    /// "owner" or "instructor". There is no third value — a learner never
    /// gets a token.
    let role: String
    let isOwner: Bool
}

struct SignInResult: Codable, Sendable {
    let token: String
    let expiresAt: String
    let user: StaffUser
}

struct Lesson: Codable, Sendable, Hashable, Identifiable {
    let id: String
    let startTime: String
    let endTime: String
    let dateLabel: String
    let timeLabel: String
    let price: Double
    let status: String
    let clientName: String
    let instructorName: String
    let serviceAddress: String
    let transmission: String
    /// Whether this viewer may act on the lesson. The buttons are hidden
    /// when it is false; the server refuses them either way.
    let mine: Bool
    let past: Bool

    // Only the detail endpoint sends these, which is why they are optional
    // rather than empty strings: a list of forty lessons has no business
    // carrying forty phone numbers.
    let clientEmail: String?
    let clientPhone: String?

    var state: LessonState { LessonState(status) }
}

/// The handful of states a lesson can be in, so the colour and the symbol
/// are decided once instead of in every view.
enum LessonState: Sendable {
    case confirmed, completed, cancelled, noShow, other(String)

    init(_ raw: String) {
        switch raw {
        case "confirmed": self = .confirmed
        case "completed": self = .completed
        case "cancelled": self = .cancelled
        case "no_show": self = .noShow
        default: self = .other(raw)
        }
    }

    var label: String {
        switch self {
        case .confirmed: "Confirmed"
        case .completed: "Completed"
        case .cancelled: "Cancelled"
        case .noShow: "No show"
        case .other(let raw): raw.replacingOccurrences(of: "_", with: " ").capitalized
        }
    }

    var symbol: String {
        switch self {
        case .confirmed: "calendar"
        case .completed: "checkmark.circle.fill"
        case .cancelled: "xmark.circle.fill"
        case .noShow: "person.fill.xmark"
        case .other: "questionmark.circle"
        }
    }

    var isOpen: Bool { if case .confirmed = self { true } else { false } }
}

struct Stat: Codable, Sendable, Hashable, Identifiable {
    let label: String
    let value: String
    let note: String
    var id: String { label + note }
}

struct Today: Codable, Sendable {
    let date: String
    let dateLabel: String
    let stats: [Stat]
    let bookings: [Lesson]
}

struct LessonList: Codable, Sendable {
    let scope: String
    let query: String
    let bookings: [Lesson]
}

struct Learner: Codable, Sendable, Hashable, Identifiable {
    let id: String
    let name: String
    let email: String
    let phone: String
    let address: String
    /// Somebody who booked once without making an account. They have no
    /// password and reach their booking only through the emailed link, so
    /// staff need to see which is which.
    let guest: Bool
    let bookings: Int
    let credit: Double
}

struct LearnerList: Codable, Sendable {
    let query: String
    let clients: [Learner]
}

struct LearnerDetail: Codable, Sendable {
    let id: String
    let name: String
    let email: String
    let phone: String
    let address: String
    let guest: Bool
    let bookings: Int
    let credit: Double
    /// Lessons that actually happened. Not the same number as past.count,
    /// which includes the ones they cancelled and the ones they did not
    /// turn up to.
    let taken: Int
    let upcoming: [Lesson]
    let past: [Lesson]
}

/// What a staff member can do to a lesson. The raw values are the server's
/// intents; nothing else is accepted.
enum LessonAction: String, Sendable, CaseIterable, Identifiable {
    case complete
    case noShow = "no_show"
    case cancelSchool = "cancel_school"
    case cancelUnreachable = "cancel_unreachable"
    case cancelClient = "cancel_client"

    var id: String { rawValue }

    var title: String {
        switch self {
        case .complete: "Mark as done"
        case .noShow: "Didn't turn up"
        case .cancelSchool: "Cancel — our side"
        case .cancelUnreachable: "Can't reach the address"
        case .cancelClient: "Cancel — learner asked"
        }
    }

    var symbol: String {
        switch self {
        case .complete: "checkmark.circle"
        case .noShow: "person.fill.xmark"
        case .cancelSchool: "xmark.circle"
        case .cancelUnreachable: "mappin.slash"
        case .cancelClient: "person.crop.circle.badge.xmark"
        }
    }

    /// Everything except completing a lesson moves money and sends mail,
    /// and none of it can be undone from this app.
    var isDestructive: Bool { self != .complete }

    /// What the confirmation says. Each one names the actual consequence —
    /// "are you sure?" tells somebody nothing they did not already know.
    var consequence: String {
        switch self {
        case .complete:
            "The lesson will be recorded as taught."
        case .noShow:
            "The learner didn't attend. The cancellation fee in the school's policy will be charged."
        case .cancelSchool:
            "The school is cancelling. The learner is credited in full and any card payment is refunded."
        case .cancelUnreachable:
            "Recorded as a school cancellation because the address can't be reached. The learner is credited in full and refunded, and told why."
        case .cancelClient:
            "The learner asked to cancel, so the school's notice policy applies and a fee may be kept."
        }
    }
}
