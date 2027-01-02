package org.github.tess1o.geopulse.streaming.model.dto;

import com.fasterxml.jackson.annotation.JsonInclude;
import com.fasterxml.jackson.annotation.JsonPropertyOrder;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.github.tess1o.geopulse.geocoding.dto.LocationTimezoneDTO;

import java.time.Instant;

/**
 * DTO representing a gap in GPS data within a timeline.
 * Represents periods where no GPS data is available between two points,
 * indicating unknown user activity during that time.
 */
@Data
@NoArgsConstructor
@AllArgsConstructor
@JsonPropertyOrder({"id", "startTime", "endTime", "durationSeconds", "durationMinutes"})
public class TimelineDataGapDTO {

    /**
     * Database ID for targeting this gap in corrections.
     */
    private Long id;
    
    /**
     * Start time of the data gap
     */
    private Instant startTime;
    
    /**
     * End time of the data gap  
     */
    private Instant endTime;
    
    /**
     * Duration of the gap in seconds
     */
    private long durationSeconds;

    /**
     * True when this is the currently open/ongoing gap from the latest GPS point to now.
     * Ongoing gaps are not convertible to manual stays or trips.
     */
    private boolean ongoing;
    private int activeEditCount;

    /**
     * Where the user most likely still is: the place of the stay the ongoing gap follows. A guess for display only,
     * never stored; absent after a trip, when the last point is too old, and for anyone but the owner.
     */
    @JsonInclude(JsonInclude.Include.NON_NULL)
    private String likelyPlaceName;

    /** Why the timeline engine created this event as it is; absent until the timeline is regenerated. */
    @JsonInclude(JsonInclude.Include.NON_NULL)
    private TimelineExplanationDTO explanation;

    /**
     * Local timezones at the gap start and end, taken from the timeline items right before and after the gap
     * (absent at the edges of the requested range). Only set when the client requests location timezones.
     */
    @JsonInclude(JsonInclude.Include.NON_NULL)
    private LocationTimezoneDTO startLocationTimezone;
    @JsonInclude(JsonInclude.Include.NON_NULL)
    private LocationTimezoneDTO endLocationTimezone;

    /**
     * Constructor that automatically calculates duration
     */
    public TimelineDataGapDTO(Long id, Instant startTime, Instant endTime) {
        this(id, startTime, endTime, false);
    }

    /**
     * Constructor that automatically calculates duration and allows ongoing flag assignment.
     */
    public TimelineDataGapDTO(Long id, Instant startTime, Instant endTime, boolean ongoing) {
        this.id = id;
        this.startTime = startTime;
        this.endTime = endTime;
        this.durationSeconds = endTime.getEpochSecond() - startTime.getEpochSecond();
        this.ongoing = ongoing;
    }
    
    /**
     * Get duration in minutes for convenience
     */
    public long getDurationMinutes() {
        return durationSeconds / 60;
    }
}
