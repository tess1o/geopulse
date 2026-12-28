package org.github.tess1o.geopulse.auth.appconnection.model;

import io.quarkus.hibernate.orm.panache.PanacheEntityBase;
import jakarta.persistence.Column;
import jakarta.persistence.Entity;
import jakarta.persistence.EnumType;
import jakarta.persistence.Enumerated;
import jakarta.persistence.Id;
import jakarta.persistence.Table;
import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Getter;
import lombok.NoArgsConstructor;
import lombok.Setter;

import java.time.Instant;
import java.util.UUID;

/** A one-time request to sign the phone app in, made in a signed-in browser. */
@Entity
@Table(name = "app_connection_requests")
@Getter
@Setter
@Builder
@NoArgsConstructor
@AllArgsConstructor
public class AppConnectionRequestEntity extends PanacheEntityBase {

    @Id
    private UUID id;

    @Column(name = "user_id", nullable = false)
    private UUID userId;

    @Column(name = "browser_session_id", nullable = false)
    private UUID browserSessionId;

    @Column(name = "code_hash", nullable = false, unique = true, length = 64)
    private String codeHash;

    /** Base64url SHA-256 of the app's secret (PKCE S256). Null until an app claimed the code. */
    @Column(name = "code_challenge", length = 43)
    private String codeChallenge;

    /** Shown by the app and the browser, so the user allows the phone in their hand. */
    @Column(name = "confirmation_number", length = 6)
    private String confirmationNumber;

    @Enumerated(EnumType.STRING)
    @Column(name = "status", nullable = false, length = 16)
    private AppConnectionStatus status;

    @Column(name = "created_at", nullable = false)
    private Instant createdAt;

    @Column(name = "expires_at", nullable = false)
    private Instant expiresAt;

    /** The stored status, or {@link AppConnectionStatus#EXPIRED} for one that ran out of time. */
    public AppConnectionStatus statusAt(Instant now) {
        boolean ended = status == AppConnectionStatus.COMPLETED || status == AppConnectionStatus.CANCELLED;
        return ended || now.isBefore(expiresAt) ? status : AppConnectionStatus.EXPIRED;
    }
}
