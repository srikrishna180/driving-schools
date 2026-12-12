import SwiftUI

/// The shell: a system tab bar, one NavigationStack per tab.
///
/// Plain TabView and NavigationStack rather than anything custom, so the
/// app inherits what the system already does properly — the large title
/// collapsing on scroll, the swipe back, the tab bar's own behaviour under
/// a keyboard, and every accessibility affordance attached to all of it.
struct RootView: View {
    @Environment(Session.self) private var session

    var body: some View {
        switch session.state {
        case .checking:
            // Deliberately not the sign-in screen. Flashing a login form at
            // somebody who is already signed in is the worse mistake, and
            // this is usually one request long.
            ProgressView("Signing in…")
                .task { await session.restore() }

        case .signedOut:
            SignInView()

        case .signedIn(let user):
            TabView {
                Tab("Today", systemImage: "sun.max") {
                    NavigationStack { TodayView() }
                }
                Tab("Lessons", systemImage: "calendar") {
                    NavigationStack { LessonsView() }
                }
                // Hidden outright for an instructor, not disabled. A
                // disabled tab is a thing they can see and cannot have,
                // and the server answers 404 for them anyway — the list
                // carries contact details and spending for people they
                // never teach.
                if user.isOwner {
                    Tab("Learners", systemImage: "person.2") {
                        NavigationStack { LearnersView() }
                    }
                }
                Tab("Settings", systemImage: "gearshape") {
                    NavigationStack { SettingsView() }
                }
            }
        }
    }
}
