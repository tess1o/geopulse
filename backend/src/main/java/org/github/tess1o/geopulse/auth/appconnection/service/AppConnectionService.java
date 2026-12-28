package org.github.tess1o.geopulse.auth.appconnection.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.auth.appconnection.model.AppAuthorizationResponse;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionClaimResponse;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionRequestEntity;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionResponse;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionStatus;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionStatusResponse;
import org.github.tess1o.geopulse.auth.appconnection.repository.AppConnectionRequestRepository;
import org.github.tess1o.geopulse.auth.model.AuthResponse;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.auth.service.DemoModeService;
import org.github.tess1o.geopulse.auth.session.model.SessionContext;
import org.github.tess1o.geopulse.auth.session.repository.UserSessionRepository;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.shared.security.CryptoUtils;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.service.UserService;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.time.Duration;
import java.time.Instant;
import java.util.HexFormat;
import java.util.Optional;
import java.util.UUID;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.ACCESS_DENIED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.APP_CONNECTION_DENIED;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.APP_CONNECTION_INVALID;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.NOT_FOUND;

/**
 * Signs the phone app in from a signed-in browser, without a password. Two ways, one table:
 * <ul>
 *     <li>From a computer: {@link #create} makes a code for a QR code, the app {@link #claim}s it with the hash of its
 *     own secret, the user {@link #approve}s it in the browser after comparing a number, and the app
 *     {@link #redeem}s it with the secret. The code alone gives nothing.</li>
 *     <li>In the phone's own browser, opened by the app: {@link #authorize} makes a code that is already approved and
 *     bound to that app's secret.</li>
 * </ul>
 * Every step locks the row, so a code has one claimer and is redeemed once.
 */
@ApplicationScoped
@Slf4j
public class AppConnectionService {

    /** Time to scan the code. */
    static final Duration CODE_LIFETIME = Duration.ofMinutes(5);
    /** Time to compare the number and allow the phone. */
    static final Duration CONFIRMATION_LIFETIME = Duration.ofMinutes(3);
    /** Time for the app to fetch its session once it was allowed. */
    static final Duration REDEEM_LIFETIME = Duration.ofMinutes(2);
    private static final Duration RETENTION = Duration.ofDays(1);

    private static final int CODE_BYTES = 24;
    private static final int CONFIRMATION_DIGITS = 6;
    private static final String DIGITS = "0123456789";

    @Inject
    AppConnectionRequestRepository repository;

    @Inject
    UserSessionRepository sessionRepository;

    @Inject
    AuthenticationService authenticationService;

    @Inject
    UserService userService;

    @Inject
    DemoModeService demoModeService;

    @ConfigProperty(name = "geopulse.public-base-url")
    Optional<String> publicBaseUrl;

    /** A new code for the QR code. The browser's previous one stops working. */
    @Transactional
    public AppConnectionResponse create(UUID userId, UUID browserSessionId) {
        Instant now = Instant.now();
        repository.deleteExpiredBefore(now.minus(RETENTION));
        repository.cancelOpen(browserSessionId);
        String code = CryptoUtils.randomUrlSafeToken(CODE_BYTES);
        AppConnectionRequestEntity request = persist(userId, browserSessionId, code, null,
                AppConnectionStatus.WAITING, now, CODE_LIFETIME);
        return new AppConnectionResponse(request.getId(), code, request.getExpiresAt(), firstPublicBaseUrl());
    }

    /** A code for the app that opened this browser and sent its challenge along. */
    @Transactional
    public AppAuthorizationResponse authorize(UUID userId, UUID browserSessionId, String codeChallenge) {
        Instant now = Instant.now();
        repository.deleteExpiredBefore(now.minus(RETENTION));
        String code = CryptoUtils.randomUrlSafeToken(CODE_BYTES);
        AppConnectionRequestEntity request = persist(userId, browserSessionId, code, codeChallenge,
                AppConnectionStatus.APPROVED, now, REDEEM_LIFETIME);
        return new AppAuthorizationResponse(code, request.getExpiresAt());
    }

    @Transactional
    public AppConnectionStatusResponse status(UUID id, UUID browserSessionId) {
        AppConnectionRequestEntity request = repository.findOwn(id, browserSessionId)
                .orElseThrow(AppConnectionService::notFound);
        return new AppConnectionStatusResponse(request.statusAt(Instant.now()), request.getConfirmationNumber(),
                request.getExpiresAt());
    }

    @Transactional
    public void approve(UUID id, UUID browserSessionId) {
        Instant now = Instant.now();
        AppConnectionRequestEntity request = repository.findOwnForUpdate(id, browserSessionId)
                .orElseThrow(AppConnectionService::notFound);
        if (request.statusAt(now) != AppConnectionStatus.CLAIMED) {
            throw invalid();
        }
        request.setStatus(AppConnectionStatus.APPROVED);
        request.setExpiresAt(now.plus(REDEEM_LIFETIME));
    }

    /** Denies the phone or drops the code. Has no effect once the session was issued. */
    @Transactional
    public void cancel(UUID id, UUID browserSessionId) {
        AppConnectionRequestEntity request = repository.findOwnForUpdate(id, browserSessionId)
                .orElseThrow(AppConnectionService::notFound);
        if (request.getStatus() != AppConnectionStatus.COMPLETED) {
            request.setStatus(AppConnectionStatus.CANCELLED);
        }
    }

    /**
     * Binds a scanned code to the app that scanned it. The same app may repeat it, for an answer it never got; for any
     * other the code is used.
     */
    @Transactional
    public AppConnectionClaimResponse claim(String code, String codeChallenge) {
        Instant now = Instant.now();
        AppConnectionRequestEntity request = findByCode(code);
        AppConnectionStatus status = request.statusAt(now);
        boolean repeated = status == AppConnectionStatus.CLAIMED
                && sameText(request.getCodeChallenge(), codeChallenge);
        if (status != AppConnectionStatus.WAITING && !repeated) {
            throw invalid();
        }
        if (!repeated) {
            request.setCodeChallenge(codeChallenge);
            request.setConfirmationNumber(CryptoUtils.randomString(DIGITS, CONFIRMATION_DIGITS));
            request.setStatus(AppConnectionStatus.CLAIMED);
            request.setExpiresAt(now.plus(CONFIRMATION_LIFETIME));
        }
        return new AppConnectionClaimResponse(request.getConfirmationNumber(), request.getExpiresAt());
    }

    /** The app's session, or empty while the user has not allowed it yet. */
    @Transactional
    public Optional<AuthResponse> redeem(String code, String codeVerifier, SessionContext context) {
        Instant now = Instant.now();
        AppConnectionRequestEntity request = findByCode(code);
        if (!sameText(request.getCodeChallenge(), challengeOf(codeVerifier))) {
            throw invalid();
        }
        return switch (request.statusAt(now)) {
            case CLAIMED -> Optional.empty();
            case CANCELLED -> throw new GeoPulseException(APP_CONNECTION_DENIED,
                    "The connection was denied in the browser.");
            case APPROVED -> Optional.of(issueSession(request, context, now));
            default -> throw invalid();
        };
    }

    private AuthResponse issueSession(AppConnectionRequestEntity request, SessionContext context, Instant now) {
        boolean browserSignedIn = sessionRepository.findByIdOptional(request.getBrowserSessionId())
                .filter(session -> session.isActiveAt(now))
                .isPresent();
        if (!browserSignedIn) {
            throw invalid();
        }
        UserEntity user = userService.findById(request.getUserId()).orElseThrow(AppConnectionService::invalid);
        // This endpoint is public, so the demo write guard, which checks who is signed in, does not see the user.
        if (demoModeService.isDemoRestricted(user)) {
            throw new GeoPulseException(ACCESS_DENIED, "This action is disabled in demo mode.");
        }
        request.setStatus(AppConnectionStatus.COMPLETED);
        AuthResponse response = authenticationService.createApiSession(user, context);
        log.info("Connected the phone app of user {}", user.getId());
        return response;
    }

    private AppConnectionRequestEntity persist(UUID userId, UUID browserSessionId, String code, String codeChallenge,
                                               AppConnectionStatus status, Instant now, Duration lifetime) {
        AppConnectionRequestEntity request = AppConnectionRequestEntity.builder()
                .id(UUID.randomUUID())
                .userId(userId)
                .browserSessionId(browserSessionId)
                .codeHash(CryptoUtils.sha256Hex(code))
                .codeChallenge(codeChallenge)
                .status(status)
                .createdAt(now)
                .expiresAt(now.plus(lifetime))
                .build();
        repository.persist(request);
        return request;
    }

    private AppConnectionRequestEntity findByCode(String code) {
        return repository.findByCodeHashForUpdate(CryptoUtils.sha256Hex(code)).orElseThrow(AppConnectionService::invalid);
    }

    /** Several addresses may be configured, separated by commas (as for OIDC): the first counts. */
    private String firstPublicBaseUrl() {
        return publicBaseUrl
                .map(value -> value.split(",")[0].trim().replaceAll("/+$", ""))
                .filter(value -> value.startsWith("https://") || value.startsWith("http://"))
                .orElse(null);
    }

    private static String challengeOf(String codeVerifier) {
        return CryptoUtils.toUrlSafe(HexFormat.of().parseHex(CryptoUtils.sha256Hex(codeVerifier)));
    }

    private static boolean sameText(String stored, String sent) {
        return stored != null && MessageDigest.isEqual(stored.getBytes(StandardCharsets.UTF_8),
                sent.getBytes(StandardCharsets.UTF_8));
    }

    private static GeoPulseException invalid() {
        return new GeoPulseException(APP_CONNECTION_INVALID,
                "This code was already used or has expired. Make a new one in GeoPulse.");
    }

    private static GeoPulseException notFound() {
        return new GeoPulseException(NOT_FOUND, "Connection request not found");
    }
}
