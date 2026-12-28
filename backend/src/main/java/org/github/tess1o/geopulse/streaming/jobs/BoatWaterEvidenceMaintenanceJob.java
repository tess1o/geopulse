package org.github.tess1o.geopulse.streaming.jobs;

import io.quarkus.scheduler.Scheduled;
import io.smallrye.common.annotation.RunOnVirtualThread;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.prometheus.GeoPulseWorkloadMetrics;
import org.github.tess1o.geopulse.streaming.service.boat.BoatSetupService;
import org.github.tess1o.geopulse.streaming.service.trips.GpsPointEnvironmentService;

import java.util.List;
import java.util.UUID;

@ApplicationScoped
@Slf4j
public class BoatWaterEvidenceMaintenanceJob {

    @Inject
    GpsPointEnvironmentService gpsPointEnvironmentService;

    @Inject
    BoatSetupService boatSetupService;

    @Inject
    GeoPulseWorkloadMetrics workloadMetrics;

    @ConfigProperty(name = "geopulse.boat.water-evidence.maintenance.max-users-per-run", defaultValue = "25")
    int maxUsersPerRun;

    @Scheduled(every = "${geopulse.boat.water-evidence.maintenance.interval:15m}",
            concurrentExecution = Scheduled.ConcurrentExecution.SKIP)
    @RunOnVirtualThread
    public void repairMissingBoatWaterEvidence() {
        long startedAtNanos = metricsStart();
        String result = "success";
        try {
            // Every GPS write is logged, Boat or not; only Boat users' entries are ever consumed.
            gpsPointEnvironmentService.forgetUsersWithoutBoat(Math.max(1, maxUsersPerRun) * 40);
        } catch (Exception e) {
            result = "error";
            log.warn("Failed to drop the Boat water evidence log of users without Boat: {}", e.getMessage(), e);
        }
        String datasetVersion = gpsPointEnvironmentService.getCurrentEnvironmentDatasetVersion();
        if (datasetVersion == null) {
            recordMaintenance(startedAtNanos, "skipped");
            return;
        }

        try {
            gpsPointEnvironmentService.dropClassifiedChanges(datasetVersion);
        } catch (Exception e) {
            result = "error";
            log.warn("Failed to drop classified Boat water evidence log rows: {}", e.getMessage(), e);
        }

        List<UUID> userIds = gpsPointEnvironmentService.usersNeedingEvidence(datasetVersion, Math.max(1, maxUsersPerRun));
        countUsers("discovered", userIds.size());

        for (UUID userId : userIds) {
            try {
                countUsers(boatSetupService.ensureReadyForEnabledUserInBackground(userId) ? "processed" : "busy", 1);
            } catch (Exception e) {
                result = "error";
                countUsers("error", 1);
                log.warn("Failed to repair Boat water evidence for user {}: {}", userId, e.getMessage(), e);
            }
        }
        recordMaintenance(startedAtNanos, result);
    }

    private long metricsStart() {
        return workloadMetrics == null ? System.nanoTime() : workloadMetrics.start();
    }

    private void recordMaintenance(long startedAtNanos, String result) {
        if (workloadMetrics == null) {
            return;
        }
        workloadMetrics.recordTimer("geopulse.boat.evidence.duration", startedAtNanos,
                "component", "boat",
                "operation", "maintenance",
                "result", result);
    }

    private void countUsers(String result, long count) {
        if (workloadMetrics == null || count <= 0) {
            return;
        }
        workloadMetrics.increment("geopulse.boat.evidence.maintenance.users", count,
                "component", "boat",
                "result", result);
    }
}
