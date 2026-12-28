import XCTest

@testable import TrackerCore

/// `GET /api/v1/timeline/preferences` of the dev backend's review user (2026-12-23): the server defaults with a
/// wider merge, plus the display-only path simplification fields this page doesn't manage.
let devTimelinePreferencesJSON = """
    {"useVelocityAccuracy":true,"staypointVelocityThreshold":9.0,"staypointMaxAccuracyThreshold":60.0,"staypointRadiusMeters":50,
    "staypointMinDurationMinutes":7,"isMergeEnabled":true,"mergeMaxDistanceMeters":400,"mergeMaxTimeGapMinutes":15,
    "tripDetectionAlgorithm":"single","pathSimplificationEnabled":true,"pathSimplificationTolerance":15.0,"pathMaxPoints":0,
    "pathAdaptiveSimplification":true,"dataGapThresholdSeconds":10800,"dataGapMinDurationSeconds":1800,
    "gapStayInferenceEnabled":false,"gapStayInferenceMaxGapHours":24,"gapTripInferenceEnabled":false,
    "gapTripInferenceMinDistanceMeters":100000,"gapTripInferenceMinGapHours":1,"gapTripInferenceMaxGapHours":24,
    "walkingMaxAvgSpeed":6.0,"walkingMaxMaxSpeed":8.0,"carEnabled":true,"motorcycleEnabled":false,
    "publicTransportationEnabled":false,"preferredMotorizedType":"CAR","carMinAvgSpeed":10.0,"carMinMaxSpeed":15.0,
    "shortDistanceKm":1.0,"tripArrivalDetectionMinDurationSeconds":90,"tripSustainedStopMinDurationSeconds":60,
    "tripArrivalMinPoints":3,"bicycleEnabled":false,"bicycleMinAvgSpeed":8.0,"bicycleMaxAvgSpeed":25.0,"bicycleMaxMaxSpeed":35.0,
    "runningEnabled":false,"runningMinAvgSpeed":7.0,"runningMaxAvgSpeed":14.0,"runningMaxMaxSpeed":18.0,"trainEnabled":false,
    "trainMinAvgSpeed":30.0,"trainMaxAvgSpeed":150.0,"trainMinMaxSpeed":80.0,"trainMaxMaxSpeed":180.0,"trainMaxSpeedVariance":15.0,
    "flightEnabled":false,"flightMinAvgSpeed":400.0,"flightMinMaxSpeed":500.0,"flightMinDistanceKm":0.0,
    "flightAltitudeDetectionEnabled":false,"flightAltitudeMinHeightMeters":300.0,"flightAltitudeMinVerticalSpeed":1.2,
    "boatEnabled":false,"boatMinWaterRatio":0.6,"boatMinWaterDistanceMeters":2000.0,"boatMinContinuousWaterDistanceMeters":1000.0,
    "boatMaxPlausibleSpeed":120.0}
    """

/// `GET /api/v1/trip-planning/boat-setup` of the same user: the water map is on the server, the user's points aren't
/// checked yet.
let devBoatSetupJSON = """
    {"status":"PENDING","datasetStatus":"READY","userEnvironmentStatus":"PENDING","phase":"GPS_WATER_EVIDENCE_NEEDS_ENRICHMENT",
    "progressPercentage":0,"processedGpsPoints":0,"totalGpsPoints":368,"docsUrl":"https://geopulse.cc/docs/user-guide/timeline/boat-setup",
    "datasetVersion":"water_surface_polygons:geopulse_water_surfaces_v1:water_surfaces_v1:1623751:1782856039","featureCount":1623751,
    "updatedAt":"2026-06-30T21:47:19.078861Z"}
    """

final class TimelinePreferencesTests: XCTestCase {
    private func dev() throws -> TimelinePreferences {
        try GeoPulseClient.decode(Data(devTimelinePreferencesJSON.utf8))
    }

    // MARK: Reading

    func testReadsEveryManagedSettingAndSkipsThePathSettingsOfTheProfile() throws {
        let prefs = try dev()
        XCTAssertEqual(prefs.values.count, TimelineSetting.allCases.count, "the server sends every setting")
        XCTAssertEqual(prefs.number(.staypointRadiusMeters), 50)
        XCTAssertEqual(prefs.number(.boatMinWaterRatio), 0.6)
        XCTAssertEqual(prefs.flag(.isMergeEnabled), true)
        XCTAssertEqual(prefs.text(.tripDetectionAlgorithm), "single")
        XCTAssertEqual(prefs.text(.preferredMotorizedType), "CAR")
        XCTAssertEqual(TimelineSetting.allCases.count, 55, "the web's TIMELINE_PREFERENCE_LABELS")
    }

    func testAValueOfTheWrongTypeIsLeftOut() throws {
        let prefs: TimelinePreferences = try GeoPulseClient.decode(
            Data(#"{"staypointRadiusMeters":true,"carEnabled":1,"walkingMaxAvgSpeed":6}"#.utf8))
        XCTAssertFalse(prefs.has(.staypointRadiusMeters))
        XCTAssertFalse(prefs.has(.carEnabled))
        XCTAssertEqual(prefs.number(.walkingMaxAvgSpeed), 6)
    }

    // MARK: Changes and the request

    func testSendsOnlyWhatChangedWithIntegersForTheServersIntegerFields() throws {
        let original = try dev()
        var prefs = original
        XCTAssertTrue(prefs.changes(from: original).isEmpty)
        prefs.set(.staypointRadiusMeters, number: 60.4)
        prefs.set(.staypointVelocityThreshold, number: 9.5)
        XCTAssertEqual(prefs.changes(from: original), [.staypointRadiusMeters, .staypointVelocityThreshold], "the web's order")
        let body = try object(prefs.request(from: original))
        XCTAssertEqual(body.count, 2)
        XCTAssertEqual(body["staypointRadiusMeters"] as? Int, 60, "an Integer field gets a whole number")
        XCTAssertEqual(body["staypointVelocityThreshold"] as? Double, 9.5)
        XCTAssertEqual(try object(original.request(from: original)).count, 0)
    }

    func testSliderValuesAreRoundedToTheSettingsPrecision() throws {
        var prefs = try dev()
        prefs.set(.shortDistanceKm, number: 1.2000000000000002)
        XCTAssertEqual(prefs.number(.shortDistanceKm), 1.2)
        prefs.set(.boatMinWaterRatio, number: 0.65000001)
        XCTAssertEqual(prefs.number(.boatMinWaterRatio), 0.65)
        prefs.set(.tripArrivalMinPoints, number: 3.6)
        XCTAssertEqual(prefs.number(.tripArrivalMinPoints), 4)
    }

    func testTheEffectOfSavingFollowsTheServersSplit() throws {
        let original = try dev()
        var prefs = original
        XCTAssertEqual(prefs.effect(from: original), .none)
        prefs.set(.walkingMaxAvgSpeed, number: 6.5)
        XCTAssertEqual(prefs.effect(from: original), .classification, "speeds only reclassify the trips")
        prefs.set(.mergeMaxTimeGapMinutes, number: 20)
        XCTAssertEqual(prefs.effect(from: original), .rebuild, "a structural change rebuilds")

        var boat = original
        boat.set(.boatEnabled, flag: true)
        XCTAssertEqual(boat.effect(from: original), .boatSetup, "turning boat detection on starts its setup")
        XCTAssertTrue(boat.enablesBoat(from: original))
        boat.set(.staypointRadiusMeters, number: 60)
        XCTAssertEqual(boat.effect(from: original), .rebuild, "with a structural change the rebuild waits for the setup")

        var off = boat
        off.set(.boatEnabled, flag: false)
        XCTAssertFalse(off.enablesBoat(from: boat))
    }

    func testProblemsOnlyForChangedValuesOutsideWhatTheWebAccepts() throws {
        var original = try dev()
        original.set(.mergeMaxDistanceMeters, number: 4000)
        var prefs = original
        XCTAssertTrue(prefs.problems(comparedTo: original).isEmpty, "a stored value outside the range doesn't block other changes")
        prefs.set(.staypointRadiusMeters, number: 2500)
        prefs.set(.dataGapThresholdSeconds, number: 30)
        let problems = prefs.problems(comparedTo: original)
        XCTAssertEqual(problems[.staypointRadiusMeters], "Between 1 and 2,000 m")
        XCTAssertEqual(problems[.dataGapThresholdSeconds], "Between 1 and 10,080 minutes")
        XCTAssertEqual(problems.count, 2)
    }

    // MARK: Showing

    func testValuesShowInTheirUnits() throws {
        var prefs = try dev()
        XCTAssertEqual(prefs.display(.staypointRadiusMeters), "50 m")
        XCTAssertEqual(prefs.display(.staypointMinDurationMinutes), "7 min")
        XCTAssertEqual(prefs.display(.staypointVelocityThreshold), "9 km/h")
        XCTAssertEqual(prefs.display(.dataGapThresholdSeconds), "3 h")
        XCTAssertEqual(prefs.display(.dataGapMinDurationSeconds), "30 min")
        XCTAssertEqual(prefs.display(.gapTripInferenceMinDistanceMeters), "100 km")
        XCTAssertEqual(prefs.display(.boatMinWaterRatio), "60%")
        XCTAssertEqual(prefs.display(.flightAltitudeMinVerticalSpeed), "1.2 m/s")
        XCTAssertEqual(prefs.display(.tripArrivalDetectionMinDurationSeconds), "90 s")
        XCTAssertEqual(prefs.display(.tripArrivalMinPoints), "3 points")
        XCTAssertEqual(prefs.display(.trainMaxSpeedVariance), "15")
        XCTAssertEqual(prefs.display(.tripDetectionAlgorithm), "Single trip")
        XCTAssertEqual(prefs.display(.carEnabled), "On")
        XCTAssertEqual(prefs.display(.gapStayInferenceMaxGapHours), "24 h")
        prefs.set(.mergeMaxTimeGapMinutes, number: 90)
        XCTAssertEqual(prefs.display(.mergeMaxTimeGapMinutes), "1 h 30 min")
        prefs.set(.dataGapThresholdSeconds, number: 5_400)
        XCTAssertEqual(prefs.display(.dataGapThresholdSeconds), "1 h 30 min")
        XCTAssertEqual(TimelineSetting.dataGapThresholdSeconds.entry(5_400), "90")
        XCTAssertEqual(TimelineSetting.dataGapThresholdSeconds.parse("90"), 5_400, "typed in minutes")
        XCTAssertEqual(TimelineSetting.gapTripInferenceMinDistanceMeters.parse("12,5"), 12_500, "typed in km")
        XCTAssertEqual(TimelineSetting.boatMinWaterRatio.parse("70"), 0.7, "typed in percent")
        XCTAssertNil(TimelineSetting.staypointRadiusMeters.parse("abc"))
    }

    func testSettingsShowWhileTheSwitchTheyDependOnIsOn() throws {
        var prefs = try dev()
        XCTAssertTrue(prefs.isShown(.staypointVelocityThreshold))
        prefs.set(.useVelocityAccuracy, flag: false)
        XCTAssertFalse(prefs.isShown(.staypointVelocityThreshold))
        XCTAssertFalse(prefs.isShown(.bicycleMinAvgSpeed), "bike detection is off")
        XCTAssertFalse(prefs.isShown(.flightAltitudeMinHeightMeters))
        prefs.set(.flightEnabled, flag: true)
        prefs.set(.flightAltitudeDetectionEnabled, flag: true)
        XCTAssertTrue(prefs.isShown(.flightAltitudeMinHeightMeters))
        XCTAssertFalse(prefs.isShown(.preferredMotorizedType), "only with more than one motor vehicle label")
        prefs.set(.motorcycleEnabled, flag: true)
        XCTAssertTrue(prefs.isShown(.preferredMotorizedType))
        XCTAssertEqual(prefs.preferredMotorizedChoices.map(\.value), ["CAR", "MOTORCYCLE"])
    }

    func testTheMotorVehicleSwitchTurnsAllItsLabelsOffAndTheCarLabelOn() throws {
        var prefs = try dev()
        prefs.set(.publicTransportationEnabled, flag: true)
        XCTAssertTrue(prefs.motorVehicleEnabled)
        prefs.motorVehicleEnabled = false
        XCTAssertEqual(
            [prefs.flag(.carEnabled), prefs.flag(.motorcycleEnabled), prefs.flag(.publicTransportationEnabled)],
            [false, false, false])
        XCTAssertFalse(prefs.isShown(.carMinAvgSpeed))
        prefs.motorVehicleEnabled = true
        XCTAssertEqual(prefs.flag(.carEnabled), true)
        XCTAssertEqual(prefs.flag(.motorcycleEnabled), false)
    }

    func testEveryPageListsItsSettingsOnceAndTheSearchFindsThem() {
        let listed = TimelinePreferencesPage.allCases.flatMap(\.sections).flatMap { $0.allSettings }
        XCTAssertEqual(listed.count, TimelineSetting.allCases.count)
        XCTAssertEqual(Set(listed), Set(TimelineSetting.allCases))
        XCTAssertEqual(TimelineSetting.mergeMaxDistanceMeters.page, .stays)
        XCTAssertEqual(TimelineSetting.boatEnabled.page, .movementTypes)
        XCTAssertEqual(TimelineSetting.tripArrivalMinPoints.page, .trips)
        XCTAssertEqual(
            TimelinePreferencesPage.movementTypes.sections.map(\.title),
            ["Walk", "Bike", "Run", "Motor Vehicle", "Train", "Flight", "Boat", "Short Trips"])
        XCTAssertEqual(TimelinePreferencesSearch.settings("radius").first, .staypointRadiusMeters)
        XCTAssertTrue(TimelinePreferencesSearch.settings("train variance").contains(.trainMaxSpeedVariance))
        XCTAssertTrue(TimelinePreferencesSearch.settings("merge").contains(.mergeMaxTimeGapMinutes))
        XCTAssertTrue(TimelinePreferencesSearch.settings("x").isEmpty, "at least 2 characters")
        // Every structural setting is off the Movement Types page, every classification one is on it.
        for setting in TimelineSetting.allCases {
            XCTAssertEqual(setting.page == .movementTypes, !setting.isStructural, setting.rawValue)
        }
    }

    // MARK: Classification checks (useClassificationValidation.js)

    func testWarnsLikeTheWebWithItsSentences() throws {
        var prefs = try dev()
        XCTAssertTrue(prefs.classificationWarnings.isEmpty, "the defaults are fine")

        prefs.set(.walkingMaxAvgSpeed, number: 9)
        XCTAssertEqual(
            prefs.classificationWarnings,
            [
                ClassificationWarning(
                    movement: .walk, severity: .error, message: "Walking max avg speed (9 km/h) cannot exceed max peak speed (8 km/h).")
            ])
        XCTAssertTrue(prefs.hasClassificationErrors)

        prefs = try dev()
        prefs.set(.bicycleEnabled, flag: true)
        prefs.set(.bicycleMinAvgSpeed, number: 12)
        XCTAssertEqual(
            prefs.classificationWarnings.map(\.message),
            [
                "Large gap (4.0 km/h) between walking max (8 km/h) and bicycle min (12 km/h). Trips in this range will be classified as UNKNOWN."
            ])
        XCTAssertFalse(prefs.hasClassificationErrors, "a gap is only a warning")

        prefs = try dev()
        prefs.set(.flightEnabled, flag: true)
        prefs.set(.trainEnabled, flag: true)
        prefs.set(.flightMinAvgSpeed, number: 150)
        prefs.set(.flightMinMaxSpeed, number: 150)
        XCTAssertEqual(
            prefs.classificationWarnings.map(\.message),
            [
                "Flight min avg speed (150 km/h) is at or below train max avg speed (150 km/h). Flight is checked first, so train trips in this range will be classified as FLIGHT.",
                "Flight min peak speed (150 km/h) is at or below train max peak speed (180 km/h). Flight is checked first, so train trips in this range will be classified as FLIGHT.",
                "Flight min peak speed (150 km/h) is low and no minimum flight distance is set. Fast car trips or short trips with GPS jumps may be classified as FLIGHT. Consider setting a minimum distance."
            ])
        XCTAssertEqual(Set(prefs.classificationWarnings.map(\.movement)), [.flight])

        prefs = try dev()
        prefs.set(.boatEnabled, flag: true)
        prefs.set(.boatMinContinuousWaterDistanceMeters, number: 3000)
        XCTAssertEqual(
            prefs.classificationWarnings.first?.message,
            "Boat continuous water distance (3000 m) cannot exceed total water distance (2000 m).")
        prefs.set(.boatEnabled, flag: false)
        XCTAssertTrue(prefs.classificationWarnings.isEmpty, "only for types that are on")
    }

    // MARK: Confirmations

    func testConfirmationsSayWhatSavingDoes() throws {
        let original = try dev()
        var prefs = original
        prefs.set(.walkingMaxAvgSpeed, number: 6.5)
        XCTAssertEqual(prefs.confirmation(from: original, boat: nil)?.action, "Update Movement Types")
        prefs.set(.staypointRadiusMeters, number: 60)
        XCTAssertEqual(prefs.confirmation(from: original, boat: nil)?.action, "Save & Rebuild")

        var boat = original
        boat.set(.boatEnabled, flag: true)
        let status: BoatSetupStatus = try GeoPulseClient.decode(Data(devBoatSetupJSON.utf8))
        let confirmation = try XCTUnwrap(boat.confirmation(from: original, boat: status))
        XCTAssertEqual(confirmation.title, "Turn On Boat Detection?")
        XCTAssertEqual(confirmation.action, "Turn On & Start Setup")
        XCTAssertTrue(confirmation.message.contains("already on the server"), confirmation.message)
        var ready = status
        ready.status = "READY"
        XCTAssertEqual(boat.confirmation(from: original, boat: ready)?.action, "Turn On")
        XCTAssertTrue(boat.confirmation(from: original, boat: nil)?.message.contains("800–900 MB") == true)
        XCTAssertNil(original.confirmation(from: original, boat: nil))
    }

    // MARK: Boat setup

    func testBoatSetupStatusReadsLikeTheWeb() throws {
        let status: BoatSetupStatus = try GeoPulseClient.decode(Data(devBoatSetupJSON.utf8))
        XCTAssertEqual(status.title, "Boat setup required")
        XCTAssertEqual(status.phaseText, "GPS water evidence needs enrichment")
        XCTAssertTrue(status.needsAction)
        XCTAssertFalse(status.isRunning)
        XCTAssertEqual(status.totalGpsPoints, 368)

        let failed: BoatSetupStatus = try GeoPulseClient.decode(
            Data(
                """
                {"jobId":"5b9c","status":"FAILED","datasetStatus":"FAILED","phase":"WATER_DATASET_SETUP_FAILED","progressPercentage":12,
                 "errorCode":"IMPORT_FAILED","error":{"key":"boatSetup.errors.download","parameters":{},"fallback":"The download stopped."}}
                """.utf8))
        XCTAssertEqual(failed.title, "Boat setup failed")
        XCTAssertEqual(failed.errorText, "The download stopped.")
        XCTAssertTrue(failed.needsAction)
        let running: BoatSetupStatus = try GeoPulseClient.decode(
            Data(
                """
                {"jobId":"5b9c","status":"RUNNING","datasetStatus":"DOWNLOADING","phase":"something new","progressPercentage":40,
                 "downloadedBytes":367001600,"totalBytes":880803840}
                """.utf8))
        XCTAssertEqual(BoatSetupStatus.startConfirmation(status).action, "Start Setup")
        XCTAssertTrue(BoatSetupStatus.startConfirmation(status).message.contains("water map"))
        XCTAssertEqual(BoatSetupStatus.startConfirmation(failed).action, "Retry Setup")
        XCTAssertEqual(BoatSetupStatus.startConfirmation(failed).title, "Retry Boat Setup?")
        XCTAssertEqual(running.phaseText, "Preparing Boat setup...", "an unknown phase")
        XCTAssertEqual(running.downloadText, "Downloaded 350.0 MB / 840.0 MB")
        XCTAssertTrue(running.isRunning)
        XCTAssertFalse(running.needsAction)
    }

    // MARK: Export and import

    func testExportsTheWebsFileAndImportsItBack() throws {
        let saved = try dev()
        let date = Date(timeIntervalSince1970: 1_798_000_000)
        let file = try object(saved.exportDocument(exportedAt: date))
        XCTAssertEqual(file["schemaVersion"] as? String, "timeline-preferences.v1")
        XCTAssertEqual(file["exportedAt"] as? String, "2026-12-23T04:26:40.000Z")
        let preferences = try XCTUnwrap(file["preferences"] as? [String: Any])
        XCTAssertEqual(preferences.count, 55, "managed settings only")
        XCTAssertNil(preferences["pathSimplificationEnabled"])
        XCTAssertEqual(TimelinePreferences.exportFileName(date), "timeline-preferences.v1.2026-12-23T04-26-40-000Z.json")

        let imported = try TimelinePreferences.imported(saved.exportDocument(exportedAt: date))
        XCTAssertTrue(saved.importChanges(imported).isEmpty, "the same settings")

        let other = Data(
            """
            {"schemaVersion":"timeline-preferences.v1","preferences":{"staypointRadiusMeters":80,"walkingMaxAvgSpeed":6.0,
             "tripDetectionAlgorithm":"zigzag","carEnabled":"yes","unknownSetting":1,"bicycleEnabled":true}}
            """.utf8)
        let changes = saved.importChanges(try TimelinePreferences.imported(other))
        XCTAssertEqual(changes.map(\.setting), [.bicycleEnabled, .staypointRadiusMeters], "by name; invalid values left out")
        XCTAssertEqual(changes.map(\.current), [.flag(false), .number(50)])
        var applied = saved
        applied.apply(changes)
        XCTAssertEqual(applied.effect(from: saved), .rebuild)
        XCTAssertEqual(try object(applied.request(from: saved)).count, 2)
    }

    func testImportRefusesFilesLikeTheWeb() {
        func message(_ text: String) -> String? {
            do {
                _ = try TimelinePreferences.imported(Data(text.utf8))
                return nil
            } catch { return error.localizedDescription }
        }
        XCTAssertEqual(message("[1]"), "Invalid import file format.")
        XCTAssertEqual(message("not json"), "Failed to parse imported configuration file.")
        XCTAssertEqual(
            message(#"{"schemaVersion":"v2","preferences":{}}"#), "Unsupported schema version. Expected timeline-preferences.v1.")
        XCTAssertEqual(message(#"{"schemaVersion":"timeline-preferences.v1"}"#), "Import file does not contain a valid preferences object.")
        XCTAssertEqual(
            message(#"{"schemaVersion":"timeline-preferences.v1","preferences":{"a":1}}"#),
            "Import file contains no compatible timeline preference fields.")
    }

    // MARK: Client

    func testClientReadsSavesResetsAndRebuilds() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/timeline/preferences": { _ in HTTPResult(status: 200, body: Data(devTimelinePreferencesJSON.utf8)) },
            "PUT /geopulse/api/v1/preferences/timeline": { request in
                let body = (try? JSONSerialization.jsonObject(with: request.httpBody ?? Data())) as? [String: Any] ?? [:]
                if body["walkingMaxAvgSpeed"] != nil { return HTTPResult(status: 204) }
                if body["boatEnabled"] != nil {
                    return jsonResult(["boatSetupJobId": "b1", "boatSetupStatus": ["status": "QUEUED", "progressPercentage": 0]])
                }
                return jsonResult(["jobId": "j1"])
            },
            "DELETE /geopulse/api/v1/preferences/timeline": { _ in jsonResult(["jobId": "j2"]) },
            "POST /geopulse/api/v1/timeline/jobs": { _ in jsonResult(["jobId": "j3"]) },
            "GET /geopulse/api/v1/trip-planning/boat-setup": { _ in HTTPResult(status: 200, body: Data(devBoatSetupJSON.utf8)) },
            "POST /geopulse/api/v1/trip-planning/boat-setup": { _ in jsonResult(["jobId": "b2", "status": ["status": "QUEUED"]]) },
            "GET /geopulse/api/v1/trip-planning/boat-setup/jobs/b2": { _ in
                jsonResult(["jobId": "b2", "status": "RUNNING", "progressPercentage": 30])
            }
        ])
        let client = testClient(transport)
        let prefs = try await client.timelinePreferences()
        XCTAssertEqual(prefs.number(.mergeMaxDistanceMeters), 400)

        var walk = prefs
        walk.set(.walkingMaxAvgSpeed, number: 6.5)
        let classified = try await client.updateTimelinePreferences(try walk.request(from: prefs))
        XCTAssertEqual(classified, TimelinePreferencesUpdate(), "204: the trips were reclassified")
        XCTAssertEqual(transport.body()?["walkingMaxAvgSpeed"] as? Double, 6.5)

        var radius = prefs
        radius.set(.staypointRadiusMeters, number: 60)
        let rebuilt = try await client.updateTimelinePreferences(try radius.request(from: prefs))
        XCTAssertEqual(rebuilt.jobId, "j1")

        var boat = prefs
        boat.set(.boatEnabled, flag: true)
        let setup = try await client.updateTimelinePreferences(try boat.request(from: prefs))
        XCTAssertEqual(setup.boatSetupJobId, "b1")
        XCTAssertEqual(setup.boatSetupStatus?.status, "QUEUED")

        let reset = try await client.resetTimelinePreferences()
        XCTAssertEqual(reset.jobId, "j2")
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
        let regeneration = try await client.regenerateTimeline()
        XCTAssertEqual(regeneration, "j3")

        let status = try await client.boatSetup()
        XCTAssertEqual(status.datasetStatus, "READY")
        let started = try await client.startBoatSetup()
        XCTAssertEqual(started.jobId, "b2")
        let job = try await client.boatSetupJob(id: "b2")
        XCTAssertEqual(job.progressPercentage, 30)
    }

    func testAServerRefusalCarriesItsSentence() async throws {
        let transport = RouteRecorder([
            "PUT /geopulse/api/v1/preferences/timeline": { _ in
                jsonResult(
                    [
                        "status": 400, "code": "VALIDATION_FAILED",
                        "violations": [
                            ["field": "staypointRadiusMeters", "message": "Staypoint radius must be at most 10000 meters"]
                        ]
                    ], status: 400)
            }
        ])
        do {
            _ = try await testClient(transport).updateTimelinePreferences(Data(#"{"staypointRadiusMeters":20000}"#.utf8))
            XCTFail("refused")
        } catch let APIError.http(status, _, detail) {
            XCTAssertEqual(status, 400)
            XCTAssertEqual(detail, "Staypoint radius must be at most 10000 meters")
        }
    }
}
