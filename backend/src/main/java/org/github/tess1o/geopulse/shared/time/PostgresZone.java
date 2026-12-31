package org.github.tess1o.geopulse.shared.time;

import java.time.ZoneId;
import java.time.ZoneOffset;

/**
 * Time zones as PostgreSQL {@code AT TIME ZONE} wants them. It knows the regions Java knows, but reads the sign of an
 * offset the other way round: {@code +05:30}, east of Greenwich, is {@code UTC-05:30} there.
 */
public final class PostgresZone {

    /** The zone of the user in the row {@code u}. */
    public static final String OF_USER = """
            (CASE WHEN u.timezone ~ '^(UTC|GMT|UT)?[+-]'
                THEN 'UTC' || translate(substring(u.timezone from '[+-].*$'), '+-', '-+') ELSE u.timezone END)""";

    private PostgresZone() {
    }

    public static String of(ZoneId zone) {
        // UTC+05:30 is a region for Java, but one that is only an offset.
        if (!(zone.normalized() instanceof ZoneOffset offset)) {
            return zone.getId();
        }
        if (offset.getTotalSeconds() == 0) {
            return "UTC";
        }
        return "UTC" + ZoneOffset.ofTotalSeconds(-offset.getTotalSeconds()).getId();
    }
}
