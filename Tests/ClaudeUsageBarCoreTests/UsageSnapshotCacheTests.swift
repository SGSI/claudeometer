import Foundation
import Testing
@testable import ClaudeUsageBarCore

/// Fixed clock — the whole point of these cases is the age arithmetic.
private let now = Date(timeIntervalSince1970: 1_893_456_000)

private func snapshot(age: TimeInterval, five: Double = 37, seven: Double = 61) -> UsageSnapshot {
    UsageSnapshot(
        accountEmail: "someone@example.com",
        orgUUID: "org-1",
        fetchedAt: now.addingTimeInterval(-age),
        usage: UsageResponse(
            fiveHour: UsageWindow(utilization: five, resetsAt: now.addingTimeInterval(3600)),
            sevenDay: UsageWindow(utilization: seven, resetsAt: now.addingTimeInterval(3 * 86400))
        )
    )
}

/// Each test gets its own directory, so nothing touches the real
/// ~/Library/Application Support/Claudeometer cache.
private final class TempDirectory {
    let url: URL

    init() throws {
        url = URL(fileURLWithPath: NSTemporaryDirectory())
            .appendingPathComponent("claudeometer-cache-tests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    }

    deinit {
        try? FileManager.default.removeItem(at: url)
    }
}

@Suite("UsageSnapshotCache.isFresh")
struct UsageSnapshotCacheFreshnessTests {
    @Test("a recent reading is worth showing")
    func recentIsFresh() {
        #expect(UsageSnapshotCache.isFresh(snapshot(age: 0), now: now))
        #expect(UsageSnapshotCache.isFresh(snapshot(age: 37 * 60), now: now))
    }

    @Test("the age bound is inclusive")
    func boundIsInclusive() {
        #expect(UsageSnapshotCache.isFresh(snapshot(age: UsageSnapshotCache.maxAge), now: now))
        #expect(!UsageSnapshotCache.isFresh(snapshot(age: UsageSnapshotCache.maxAge + 1), now: now))
    }

    // Past the 5-hour window the reading describes a window that has almost
    // certainly rolled over, so a stored 95% could really be 0% — worse than
    // showing nothing.
    @Test("a reading older than the 5-hour window is not worth showing")
    func staleIsRejected() {
        #expect(!UsageSnapshotCache.isFresh(snapshot(age: 6 * 3600), now: now))
        #expect(!UsageSnapshotCache.isFresh(snapshot(age: 3 * 86400), now: now))
    }

    // A future stamp means the clock moved (or the file was edited). Rendering it
    // would produce a negative age — "Updated in 4m".
    @Test("a reading stamped in the future is rejected")
    func futureIsRejected() {
        #expect(!UsageSnapshotCache.isFresh(snapshot(age: -60), now: now))
    }
}

@Suite("UsageSnapshotCache round trip")
struct UsageSnapshotCacheIOTests {
    @Test("a saved snapshot loads back intact")
    func roundTrips() throws {
        let dir = try TempDirectory()
        let original = snapshot(age: 10 * 60)

        UsageSnapshotCache.save(original, directory: dir.url)
        let loaded = UsageSnapshotCache.load(directory: dir.url, now: now)

        // Equatable covers every field, including the nested windows — so a
        // renamed CodingKey or a date-strategy mismatch fails here.
        #expect(loaded == original)
    }

    @Test("percentages and reset times survive the round trip")
    func preservesValues() throws {
        let dir = try TempDirectory()
        UsageSnapshotCache.save(snapshot(age: 60, five: 22.5, seven: 47.25), directory: dir.url)

        let loaded = try #require(UsageSnapshotCache.load(directory: dir.url, now: now))
        #expect(loaded.usage.fiveHour?.utilization == 22.5)
        #expect(loaded.usage.sevenDay?.utilization == 47.25)
        #expect(loaded.usage.fiveHour?.resetsAt == now.addingTimeInterval(3600))
        #expect(loaded.accountEmail == "someone@example.com")
    }

    @Test("an absent cache is nil, not a crash")
    func missingFile() throws {
        let dir = try TempDirectory()
        #expect(UsageSnapshotCache.load(directory: dir.url, now: now) == nil)
    }

    // A truncated or hand-edited file must degrade to "no cache" rather than
    // taking the app down at launch — `load` runs before anything else is set up.
    @Test("a corrupt cache is ignored")
    func corruptFile() throws {
        let dir = try TempDirectory()
        try Data("{ not json".utf8).write(to: dir.url.appendingPathComponent("last-usage.json"))
        #expect(UsageSnapshotCache.load(directory: dir.url, now: now) == nil)
    }

    @Test("valid json of the wrong shape is ignored")
    func wrongShape() throws {
        let dir = try TempDirectory()
        try Data(#"{"unexpected": true}"#.utf8).write(to: dir.url.appendingPathComponent("last-usage.json"))
        #expect(UsageSnapshotCache.load(directory: dir.url, now: now) == nil)
    }

    @Test("a stale file on disk loads as nil")
    func staleFileNotReturned() throws {
        let dir = try TempDirectory()
        UsageSnapshotCache.save(snapshot(age: 8 * 3600), directory: dir.url)
        #expect(UsageSnapshotCache.load(directory: dir.url, now: now) == nil)
    }

    @Test("saving twice keeps the newer reading")
    func overwrites() throws {
        let dir = try TempDirectory()
        UsageSnapshotCache.save(snapshot(age: 3600, five: 10), directory: dir.url)
        UsageSnapshotCache.save(snapshot(age: 60, five: 90), directory: dir.url)

        let loaded = try #require(UsageSnapshotCache.load(directory: dir.url, now: now))
        #expect(loaded.usage.fiveHour?.utilization == 90)
    }

    /// The cache is written to disk unencrypted, so it must never carry anything
    /// sensitive — the OAuth token in particular lives only in the Keychain.
    @Test("the persisted file contains no credentials")
    func persistsNoSecrets() throws {
        let dir = try TempDirectory()
        UsageSnapshotCache.save(snapshot(age: 60), directory: dir.url)

        let raw = try String(contentsOf: dir.url.appendingPathComponent("last-usage.json"), encoding: .utf8)
        for forbidden in ["accessToken", "access_token", "refreshToken", "Bearer", "sk-ant"] {
            #expect(!raw.contains(forbidden), "cache leaked \(forbidden)")
        }
    }
}
