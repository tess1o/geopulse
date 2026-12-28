import SwiftUI

struct ContentView: View {
    @EnvironmentObject private var tracker: TrackerController
    @EnvironmentObject private var router: AppRouter

    var body: some View {
        if tracker.isConfigured {
            // Five tabs, so none ends up under "More": tracking, Settings, the Log, your data pages and the web UI are in Library.
            TabView(selection: $router.tab) {
                TimelineScreen()
                    .tabItem { Label("Timeline", systemImage: "map") }
                    .tag(AppRouter.Tab.timeline)
                FriendsScreen()
                    .tabItem { Label("Friends", systemImage: "person.2") }
                    .tag(AppRouter.Tab.friends)
                TripsScreen()
                    .tabItem { Label("Trips", systemImage: "suitcase") }
                    .tag(AppRouter.Tab.trips)
                InsightsScreen()
                    .tabItem { Label("Insights", systemImage: "chart.bar.xaxis") }
                    .tag(AppRouter.Tab.insights)
                LibraryView()
                    .tabItem { Label("Library", systemImage: "books.vertical") }
                    .tag(AppRouter.Tab.library)
            }
            .fullScreenCover(isPresented: $router.webShown) {
                WebUIView().environmentObject(router)
            }
        } else {
            SignInFlow(presented: false)
        }
    }
}
