package org.github.tess1o.geopulse.auth.appconnection.model;

/** States of a request to connect the phone app. {@link #EXPIRED} is only reported, never stored. */
public enum AppConnectionStatus {
    /** The code is shown; no app has it yet. */
    WAITING,
    /** An app claimed the code; the user compares its number and allows or denies it in the browser. */
    CLAIMED,
    /** The app that claimed the code may exchange it for a session. */
    APPROVED,
    /** The session was issued. */
    COMPLETED,
    /** Denied, closed or replaced by a new code. */
    CANCELLED,
    EXPIRED
}
