package org.github.tess1o.geopulse.coverage.rest;

import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import jakarta.annotation.security.RolesAllowed;
import jakarta.inject.Inject;
import jakarta.validation.constraints.Min;
import jakarta.ws.rs.GET;
import jakarta.ws.rs.POST;
import jakarta.ws.rs.PUT;
import jakarta.ws.rs.Path;
import jakarta.ws.rs.PathParam;
import jakarta.ws.rs.Produces;
import jakarta.ws.rs.QueryParam;
import jakarta.ws.rs.Consumes;
import jakarta.ws.rs.core.MediaType;
import org.github.tess1o.geopulse.auth.service.CurrentUserService;
import org.github.tess1o.geopulse.coverage.CoverageDefaults;
import org.github.tess1o.geopulse.coverage.model.CoverageCells;
import org.github.tess1o.geopulse.coverage.model.CoverageSettingsRequest;
import org.github.tess1o.geopulse.coverage.model.CoverageSummary;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.model.CoverageTile;
import org.github.tess1o.geopulse.coverage.model.CoverageTileRange;
import org.github.tess1o.geopulse.coverage.service.CoverageProcessingService;
import org.github.tess1o.geopulse.coverage.service.CoverageRebuildingException;
import org.github.tess1o.geopulse.coverage.service.CoverageService;
import org.github.tess1o.geopulse.user.model.UserEntity;

import java.util.Map;
import java.util.UUID;

import org.eclipse.microprofile.openapi.annotations.responses.APIResponse;
import org.eclipse.microprofile.openapi.annotations.tags.Tag;
import org.github.tess1o.geopulse.shared.openapi.ApiTags;
import org.eclipse.microprofile.openapi.annotations.Operation;
import org.eclipse.microprofile.openapi.annotations.parameters.Parameter;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.*;

@Path("/coverage")
@Produces(MediaType.APPLICATION_JSON)
@Consumes(MediaType.APPLICATION_JSON)
@RolesAllowed({"USER", "ADMIN"})
@Tag(name = ApiTags.COVERAGE)
public class CoverageResource {

    private final CoverageService coverageService;
    private final CoverageProcessingService processingService;
    private final CurrentUserService currentUserService;

    @Inject
    public CoverageResource(CoverageService coverageService,
                            CoverageProcessingService processingService,
                            CurrentUserService currentUserService) {
        this.coverageService = coverageService;
        this.processingService = processingService;
        this.currentUserService = currentUserService;
    }

    @GET
    @Path("/status")
    @Operation(summary = "Get coverage status",
            description = "Returns whether coverage is enabled for the signed-in user and the state of coverage "
                    + "processing: whether it is running, how many months of history are left to rebuild, whether "
                    + "the map is being rebuilt, the timestamp of the newest GPS point processed, and a revision that "
                    + "changes whenever the map or the area total changes.")
    public CoverageStatus getCoverageStatus() {
        UUID userId = currentUserService.getCurrentUserId();
        return coverageService.getCoverageStatus(userId);
    }

    @PUT
    @Path("/settings")
    @APIResponse(responseCode = "200", description = "Coverage settings updated")
    @APIResponse(responseCode = "400", description = "Invalid coverage settings")
    @Operation(summary = "Enable or disable coverage",
            description = "Turns coverage on or off for the signed-in user. Turning it on for the first time "
                    + "calculates coverage from existing GPS points in the background. Turning it off stops a "
                    + "calculation in progress once the month or batch of points it is saving is done; status reports "
                    + "processing until then. The coverage calculated so far is kept, and turning coverage back on "
                    + "continues from where it stopped and catches up with GPS changes made while it was off.")
    public CoverageStatus updateCoverageSettings(CoverageSettingsRequest request) {
        if (request == null || request.enabled() == null) {
            throw new GeoPulseException(COVERAGE_ENABLED_REQUIRED, "enabled is required",
                    Map.of("field", "enabled"));
        }

        UUID userId = currentUserService.getCurrentUserId();
        boolean enable = request.enabled();

        coverageService.setUserCoverageEnabled(userId, enable);

        if (enable) {
            processingService.startProcessingAsync(userId);
        }

        return coverageService.getCoverageStatus(userId);
    }

    @POST
    @Path("/recalculations")
    @APIResponse(responseCode = "200", description = "Coverage recalculation started")
    @APIResponse(responseCode = "403", description = "Coverage is not enabled")
    @Operation(summary = "Recalculate coverage",
            description = "Rebuilds coverage from all GPS points in the background, month by month. Coverage must "
                    + "be enabled. The previous map stays visible until the rebuild finishes.")
    public CoverageStatus recalculateCoverage() {
        UserEntity user = currentUserService.getCurrentUser();
        if (!user.isCoverageEnabled()) {
            throw new GeoPulseException(COVERAGE_DISABLED, "Coverage is not enabled for this user");
        }

        UUID userId = user.getId();
        processingService.startFullBuildAsync(userId);

        return coverageService.getCoverageStatus(userId);
    }

    @GET
    @Path("/cells")
    @APIResponse(responseCode = "200", description = "Coverage cells retrieved")
    @APIResponse(responseCode = "400", description = "Invalid coverage query")
    @APIResponse(responseCode = "403", description = "Coverage is not enabled")
    @Operation(summary = "Get coverage cells",
            description = "Returns the explored grid cells inside a bounding box for drawing on a map, as "
                    + "`[cellX, cellY, seenCount]` in Web Mercator (EPSG:3857) cells of `gridMeters`: a cell spans "
                    + "`cellX * gridMeters` to `(cellX + 1) * gridMeters` in x, and the same for y. When the box holds "
                    + "more cells than `limit`, `truncated` is true. Coverage must be enabled.")
    public CoverageCells getCoverageCells(
            @Parameter(description = "Bounding box as `minLon,minLat,maxLon,maxLat` in degrees. Required.",
                    example = "-9.25,38.69,-9.09,38.80")
            @QueryParam("bbox") String bbox,
            @Parameter(description = "Grid cell size in meters: 20, 50 (default), 250, 1000, 5000, 20000, or 40000.",
                    example = "50")
            @QueryParam("grid") Integer gridMeters,
            @Parameter(description = "Maximum number of cells, up to 12000. Defaults to 12000.")
            @QueryParam("limit") @Min(1) Integer limit) {
        UserEntity user = currentUserService.getCurrentUser();
        if (!user.isCoverageEnabled()) {
            throw new GeoPulseException(COVERAGE_DISABLED, "Coverage is not enabled for this user");
        }

        if (bbox == null || bbox.isBlank()) {
            throw new GeoPulseException(INVALID_BOUNDING_BOX, "bbox is required (minLon,minLat,maxLon,maxLat)");
        }

        double[] bounds;
        try {
            bounds = parseBbox(bbox);
        } catch (IllegalArgumentException e) {
            throw new GeoPulseException(INVALID_BOUNDING_BOX, INVALID_BOUNDING_BOX.title(), e);
        }

        int grid = gridMeters == null ? CoverageDefaults.DEFAULT_GRID_METERS : gridMeters;
        if (!coverageService.isGridSupported(grid)) {
            throw new GeoPulseException(UNSUPPORTED_COVERAGE_GRID, "Unsupported grid size", Map.of("grid", grid));
        }
        int cellLimit = CoverageDefaults.DEFAULT_CELLS_PER_VIEW;
        if (limit != null) {
            if (limit < 1) {
                throw new GeoPulseException(INVALID_LIMIT, "limit must be greater than 0", Map.of("min", 1));
            }
            cellLimit = Math.min(limit, CoverageDefaults.MAX_CELLS_PER_VIEW);
        }

        UUID userId = user.getId();

        double minLon = Math.min(bounds[0], bounds[2]);
        double minLat = Math.min(bounds[1], bounds[3]);
        double maxLon = Math.max(bounds[0], bounds[2]);
        double maxLat = Math.max(bounds[1], bounds[3]);

        return coverageService.getCoverageCells(
                userId,
                minLon,
                minLat,
                maxLon,
                maxLat,
                grid,
                cellLimit
        );
    }

    @GET
    @Path("/tiles/{z}/{x}/{y}")
    @APIResponse(responseCode = "200", description = "Coverage tile retrieved")
    @APIResponse(responseCode = "400", description = "Invalid coverage tile or grid")
    @APIResponse(responseCode = "403", description = "Coverage is not enabled")
    @Operation(summary = "Get coverage tile",
            description = "Returns the explored grid cells that intersect the 256 px map tile `z/x/y` (XYZ scheme, Web "
                    + "Mercator), as `[cellX, cellY, seenCount]` in EPSG:3857 cells of `gridMeters`. A cell that "
                    + "crosses a tile edge is returned for both tiles. A tile may hold at most 512 cells along a side, "
                    + "so its cells are never truncated; finer grids for the zoom fail with INVALID_COVERAGE_TILE, "
                    + "except the 40000 m grid, which is always allowed. Coverage must be enabled.")
    public CoverageTile getCoverageTile(
            @Parameter(description = "Tile zoom, 0 to 24.", example = "12") @PathParam("z") int z,
            @Parameter(description = "Tile column, from 0 at -180° longitude.", example = "1206") @PathParam("x") long x,
            @Parameter(description = "Tile row, from 0 at the north edge.", example = "1540") @PathParam("y") long y,
            @Parameter(description = "Grid cell size in meters: 20, 50, 250, 1000, 5000, 20000, or 40000. Required.",
                    example = "1000")
            @QueryParam("grid") Integer gridMeters) {
        UserEntity user = currentUserService.getCurrentUser();
        if (!user.isCoverageEnabled()) {
            throw new GeoPulseException(COVERAGE_DISABLED, "Coverage is not enabled for this user");
        }
        if (gridMeters == null || !coverageService.isGridSupported(gridMeters)) {
            throw new GeoPulseException(UNSUPPORTED_COVERAGE_GRID, "Unsupported grid size",
                    Map.of("grid", String.valueOf(gridMeters)));
        }

        CoverageTileRange range;
        try {
            range = CoverageTileRange.of(z, x, y, gridMeters);
        } catch (IllegalArgumentException e) {
            throw new GeoPulseException(INVALID_COVERAGE_TILE, e.getMessage(), e);
        }
        return coverageService.getCoverageTile(user.getId(), range);
    }

    @GET
    @Path("/summary")
    @APIResponse(responseCode = "200", description = "Coverage summary retrieved")
    @APIResponse(responseCode = "400", description = "Invalid coverage grid")
    @APIResponse(responseCode = "403", description = "Coverage is not enabled")
    @APIResponse(responseCode = "409", description = "Coverage is being rebuilt")
    @Operation(summary = "Get coverage summary",
            description = "Returns totals for one grid size, such as the number of explored cells and the covered "
                    + "area. Coverage must be enabled. While coverage is being rebuilt as a whole, as after enabling "
                    + "it or recalculating, the totals are incomplete and the request fails with COVERAGE_REBUILDING.")
    public CoverageSummary getCoverageSummary(
            @Parameter(description = "Grid cell size in meters: 20, 50 (default), 250, 1000, 5000, 20000, or 40000.",
                    example = "50")
            @QueryParam("grid") Integer gridMeters) {
        UserEntity user = currentUserService.getCurrentUser();
        if (!user.isCoverageEnabled()) {
            throw new GeoPulseException(COVERAGE_DISABLED, "Coverage is not enabled for this user");
        }

        int grid = gridMeters == null ? CoverageDefaults.DEFAULT_GRID_METERS : gridMeters;
        if (!coverageService.isGridSupported(grid)) {
            throw new GeoPulseException(UNSUPPORTED_COVERAGE_GRID, "Unsupported grid size", Map.of("grid", grid));
        }

        try {
            return coverageService.getCoverageSummary(user.getId(), grid);
        } catch (CoverageRebuildingException e) {
            throw new GeoPulseException(COVERAGE_REBUILDING, "Coverage is being rebuilt", e);
        }
    }


    private double[] parseBbox(String bbox) {
        String[] parts = bbox.split(",");
        if (parts.length != 4) {
            throw new IllegalArgumentException("bbox must have 4 comma-separated values");
        }

        double[] bounds = new double[4];
        for (int i = 0; i < 4; i++) {
            bounds[i] = Double.parseDouble(parts[i].trim());
            if (!Double.isFinite(bounds[i])) {
                throw new IllegalArgumentException("bbox values must be finite numbers");
            }
        }

        if (bounds[0] < -180 || bounds[0] > 180 || bounds[2] < -180 || bounds[2] > 180) {
            throw new IllegalArgumentException("bbox longitude values must be between -180 and 180");
        }
        if (bounds[1] < -90 || bounds[1] > 90 || bounds[3] < -90 || bounds[3] > 90) {
            throw new IllegalArgumentException("bbox latitude values must be between -90 and 90");
        }

        return bounds;
    }
}
