package org.github.tess1o.geopulse.auth.oidc.service;

import com.nimbusds.jwt.JWTClaimsSet;
import io.quarkus.runtime.StartupEvent;
import io.quarkus.runtime.annotations.StaticInitSafe;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.enterprise.event.Observes;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import jakarta.ws.rs.core.MediaType;
import org.github.tess1o.geopulse.auth.oidc.http.OidcHttpClient;
import lombok.extern.slf4j.Slf4j;
import org.eclipse.microprofile.config.inject.ConfigProperty;
import org.github.tess1o.geopulse.auth.config.AuthConfigurationService;
import org.github.tess1o.geopulse.auth.exceptions.*;
import org.github.tess1o.geopulse.auth.oidc.dto.*;
import org.github.tess1o.geopulse.auth.oidc.model.OidcProviderConfiguration;
import org.github.tess1o.geopulse.auth.oidc.model.OidcSessionStateEntity;
import org.github.tess1o.geopulse.auth.oidc.model.UserOidcConnectionEntity;
import org.github.tess1o.geopulse.auth.oidc.repository.OidcSessionStateRepository;
import org.github.tess1o.geopulse.auth.oidc.repository.UserOidcConnectionRepository;
import org.github.tess1o.geopulse.admin.model.Role;
import org.github.tess1o.geopulse.admin.service.AdminBootstrapService;
import org.github.tess1o.geopulse.admin.service.SystemSettingsService;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.shared.security.CryptoUtils;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.service.UserService;

import java.text.ParseException;
import java.time.Instant;
import java.time.temporal.ChronoUnit;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;
import java.util.stream.Collectors;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.OIDC_ACCOUNT_LINKING_FAILED;

@ApplicationScoped
@Slf4j
public class OidcAuthenticationService {

    @Inject
    OidcProviderService providerService;

    @Inject
    UserService userService;

    @Inject
    OidcTokenVerifier tokenVerifier;

    @Inject
    UserOidcConnectionRepository connectionRepository;

    @Inject
    OidcSessionStateRepository sessionStateRepository;

    @Inject
    AuthConfigurationService authConfigurationService;

    @Inject
    OidcLinkingTokenService linkingTokenService;

    @Inject
    AdminBootstrapService adminBootstrapService;

    @Inject
    SystemSettingsService settingsService;

    @ConfigProperty(name = "geopulse.oidc.callback-base-url")
    @StaticInitSafe
    Optional<String> callbackBaseUrl;

    @ConfigProperty(name = "geopulse.public-base-url")
    @StaticInitSafe
    Optional<String> publicBaseUrl;

    @ConfigProperty(name = "geopulse.ui.url")
    @StaticInitSafe
    Optional<String> uiUrl;

    @ConfigProperty(name = "geopulse.oidc.state-token.expiry-minutes", defaultValue = "10")
    @StaticInitSafe
    int stateTokenExpiryMinutes;

    @ConfigProperty(name = "geopulse.coverage.enabled-by-default", defaultValue = "false")
    @StaticInitSafe
    boolean coverageEnabledByDefault;

    @Inject
    OidcHttpClient oidcHttpClient;

    @ConfigProperty(name = "geopulse.oidc.enabled", defaultValue = "false")
    @StaticInitSafe
    boolean oidcEnabled;

    void onStart(@Observes StartupEvent ev) {
        if (!oidcEnabled) {
            return;
        }

        String effectiveUrl = getEffectiveCallbackBaseUrl();
        Optional<String> callback = firstConfiguredUrl(callbackBaseUrl);
        Optional<String> publicBase = firstConfiguredUrl(publicBaseUrl);
        Optional<String> legacyUiUrl = firstConfiguredUrl(uiUrl);

        // Warn if configured value contains multiple URLs
        if (callbackBaseUrl.filter(url -> !url.isBlank() && url.contains(",")).isPresent()) {
            log.warn("OIDC CONFIGURATION WARNING: geopulse.oidc.callback-base-url contains multiple URLs: {}", callbackBaseUrl.get());
            log.warn("Only the first URL '{}' will be used for OIDC callbacks.", effectiveUrl);
        } else if (publicBaseUrl.filter(url -> !url.isBlank() && url.contains(",")).isPresent()) {
            log.warn("OIDC CONFIGURATION WARNING: geopulse.public-base-url contains multiple URLs: {}", publicBaseUrl.get());
            log.warn("Only the first URL '{}' will be used for OIDC callbacks.", effectiveUrl);
        } else if (uiUrl.filter(url -> !url.isBlank() && url.contains(",")).isPresent()) {
            log.warn("OIDC CONFIGURATION WARNING: Legacy GEOPULSE_UI_URL contains multiple URLs: {}", uiUrl.get());
            log.warn("Only the first URL '{}' will be used for OIDC callbacks.", effectiveUrl);
        }

        if (callback.isPresent()) {
            log.info("OIDC callback URL source: GEOPULSE_OIDC_CALLBACK_BASE_URL");
        } else if (publicBase.isPresent()) {
            log.info("OIDC callback URL source: GEOPULSE_PUBLIC_BASE_URL");
        } else if (legacyUiUrl.isPresent()) {
            log.warn("OIDC CONFIGURATION WARNING: Falling back to deprecated GEOPULSE_UI_URL for OIDC callback URL.");
            if (uiUrl.filter(url -> url.contains(",")).isPresent()) {
                log.warn("Only the first URL '{}' will be used for OIDC callbacks.", effectiveUrl);
            }
            log.warn("Set GEOPULSE_OIDC_CALLBACK_BASE_URL (preferred) or GEOPULSE_PUBLIC_BASE_URL.");
        } else {
            log.warn("OIDC CONFIGURATION WARNING: No callback base URL configured. Falling back to http://localhost:5555.");
            log.warn("Set GEOPULSE_OIDC_CALLBACK_BASE_URL (preferred) or GEOPULSE_PUBLIC_BASE_URL.");
        }

        log.info("OIDC callback URL: {}/oidc/callback", effectiveUrl);
    }

    /**
     * Helper method to persist OIDC connection with race condition handling.
     * Handles duplicate connection attempts by verifying ownership.
     */
    private void persistConnectionWithRaceHandling(UserOidcConnectionEntity connection, String providerName, String externalUserId) {
        try {
            connectionRepository.persistAndFlush(connection);
        } catch (jakarta.persistence.PersistenceException e) {
            if (e.getCause() instanceof org.hibernate.exception.ConstraintViolationException) {
                log.warn("Duplicate OIDC connection detected. Provider: {}, ExternalUserId: {}. Verifying ownership.",
                        providerName, externalUserId);

                // Re-query to verify the existing connection
                Optional<UserOidcConnectionEntity> existing = connectionRepository
                        .findByProviderNameAndExternalUserId(providerName, externalUserId);

                if (existing.isPresent() && existing.get().getUserId().equals(connection.getUserId())) {
                    // Same user - safe race condition, just update last login
                    existing.get().setLastLoginAt(Instant.now());
                    log.debug("Race condition resolved: connection already exists for same user");
                } else if (existing.isPresent()) {
                    // Different user - this OIDC account is already claimed
            throw new IllegalArgumentException("This OIDC account is already linked to another user", e);
                } else {
                    throw new IllegalStateException("Unique constraint violated but connection not found", e);
                }
            } else {
                throw e;
            }
        }
    }

    private void linkOrUpdateConnectionForUser(UserEntity user, String providerName, OidcUserInfo userInfo) {
        Optional<UserOidcConnectionEntity> existingProviderConnection =
                connectionRepository.findByProviderNameAndExternalUserId(providerName, userInfo.getSubject());

        if (existingProviderConnection.isPresent()) {
            UserOidcConnectionEntity connection = existingProviderConnection.get();
            if (!connection.getUserId().equals(user.getId())) {
                throw new IllegalArgumentException("This OIDC account is already linked to a different user");
            }
            updateConnectionFromUserInfo(connection, userInfo, false);
            return;
        }

        Optional<UserOidcConnectionEntity> existingUserProviderConnection =
                connectionRepository.findByUserIdAndProviderName(user.getId(), providerName);

        if (existingUserProviderConnection.isPresent()) {
            UserOidcConnectionEntity connection = existingUserProviderConnection.get();
            log.warn("Updating OIDC connection subject for user {} and provider {}. Previous subject: {}, New subject: {}",
                    user.getId(), providerName, connection.getExternalUserId(), userInfo.getSubject());
            updateConnectionFromUserInfo(connection, userInfo, true);
            return;
        }

        UserOidcConnectionEntity connection = UserOidcConnectionEntity.builder()
                .userId(user.getId())
                .providerName(providerName)
                .externalUserId(userInfo.getSubject())
                .displayName(userInfo.getName())
                .avatarUrl(userInfo.getPicture())
                .lastLoginAt(Instant.now())
                .build();

        persistConnectionWithRaceHandling(connection, providerName, userInfo.getSubject());
    }

    private void updateConnectionFromUserInfo(UserOidcConnectionEntity connection, OidcUserInfo userInfo, boolean updateExternalUserId) {
        if (updateExternalUserId) {
            connection.setExternalUserId(userInfo.getSubject());
        }
        connection.setDisplayName(userInfo.getName());
        connection.setAvatarUrl(userInfo.getPicture());
        connection.setLastLoginAt(Instant.now());
    }

    @Transactional
    public OidcLoginInitResponse initiateLogin(String providerName, UUID linkingUserId, String redirectUri, String linkingToken) {
        OidcProviderConfiguration provider = providerService.findByName(providerName)
                .orElseThrow(() -> new IllegalArgumentException("Provider not found: " + providerName));

        if (!provider.isEnabled()) {
            throw new IllegalArgumentException("Provider not enabled: " + providerName);
        }

        // Validate that provider has valid metadata
        if (provider.getAuthorizationEndpoint() == null || provider.getTokenEndpoint() == null) {
            log.error("Provider '{}' has invalid metadata. Authorization endpoint: {}, Token endpoint: {}",
                    providerName, provider.getAuthorizationEndpoint(), provider.getTokenEndpoint());
            throw new IllegalStateException("Provider metadata is not available. Please check provider configuration and discovery URL.");
        }

        // Generate state and nonce for security
        String state = generateSecureRandomString(32);
        String nonce = generateSecureRandomString(32);

        // Store session state
        OidcSessionStateEntity sessionState = OidcSessionStateEntity.builder()
                .stateToken(state)
                .nonce(nonce)
                .providerName(providerName)
                .redirectUri(redirectUri) // Store where to redirect after authentication
                .linkingUserId(linkingUserId)
                .linkingToken(linkingToken)
                .expiresAt(Instant.now().plus(stateTokenExpiryMinutes, ChronoUnit.MINUTES))
                .build();

        sessionStateRepository.persist(sessionState);

        // Build authorization URL
        String authUrl = buildAuthorizationUrl(provider, state, nonce);

        return OidcLoginInitResponse.builder()
                .authorizationUrl(authUrl)
                .state(state)
                .redirectUri(redirectUri)
                .build();
    }

    @Transactional // Ensure entire callback operation is atomic
    public OidcCallbackAuthResult handleCallback(OidcCallbackRequest request) {
        OidcSessionStateEntity sessionState = null;
        try {
            // Validate state token
            sessionState = sessionStateRepository.findByStateToken(request.getState())
                    .orElseThrow(() -> new IllegalArgumentException("Invalid state token"));

            if (sessionState.getExpiresAt().isBefore(Instant.now())) {
                throw new IllegalArgumentException("State token expired");
            }

            // Get provider configuration
            final String providerName = sessionState.getProviderName();  // Extract to final variable for lambda
            OidcProviderConfiguration provider = providerService.findByName(providerName)
                    .orElseThrow(() -> new IllegalArgumentException("Provider not found: " + providerName));

            // Exchange code for tokens
            OidcTokenResponse tokenResponse = exchangeCodeForTokens(provider, request.getCode());

            // Validate ID token and extract user info
            OidcUserInfo userInfo = validateAndExtractUserInfo(tokenResponse, provider, sessionState);

            // Check if OIDC login is enabled (with admin bypass for existing users if enabled)
            Optional<UserOidcConnectionEntity> existingConnection = connectionRepository
                    .findByProviderNameAndExternalUserId(providerName, userInfo.getSubject());

            if (existingConnection.isPresent()) {
                // Existing user - check admin bypass if enabled
                UserEntity user = existingConnection.get().getUser();
                boolean isAdmin = user.getRole() == Role.ADMIN;
                boolean bypassEnabled = authConfigurationService.isAdminLoginBypassEnabled();
                if (!authConfigurationService.isOidcLoginEnabled() && !(isAdmin && bypassEnabled)) {
                    throw new OidcLoginDisabledException("OIDC login is currently disabled");
                }
            } else {
                // New user - no bypass
                if (!authConfigurationService.isOidcLoginEnabled()) {
                    throw new OidcLoginDisabledException("OIDC login is currently disabled");
                }
            }

            // Find or create user (this method handles all user/connection logic)
            UserEntity user = findOrCreateUser(userInfo, sessionState);

            // The resource starts the GeoPulse session; keep the provider session it belongs to.
            return new OidcCallbackAuthResult(
                    user,
                    sessionState.getRedirectUri(),
                    providerName,
                    userInfo.getSubject(),
                    userInfo.getSessionId(),
                    tokenResponse.getIdToken()
            );

        } catch (OidcRegistrationDisabledException e) {
            log.warn("Registration via OIDC is disabled", e);
            throw e;
        } catch (OidcLoginDisabledException e) {
            log.warn("OIDC login is disabled", e);
            throw e;
        } catch (OidcAccountLinkingRequiredException e) {
            // Re-throw the linking exception so the REST controller can handle it properly
            throw e;
        } catch (GeoPulseException e) {
            throw e;
        } catch (Exception e) {
            log.error("OIDC callback failed: {}", e.getMessage());
            throw new OIDCAuthFailedException("OIDC authentication failed.", e);
        } finally {
            // Clean up session state in all cases (success or failure)
            // Single cleanup path eliminates redundant database queries
            if (sessionState != null) {
                try {
                    sessionStateRepository.delete(sessionState);
                } catch (Exception cleanupError) {
                    log.warn("Failed to clean up OIDC session state", cleanupError);
                }
            }
        }
    }

    private UserEntity findOrCreateUser(OidcUserInfo userInfo, OidcSessionStateEntity sessionState) {
        // Check if this is an account linking flow
        if (sessionState.getLinkingUserId() != null) {
            return linkExistingAccount(userInfo, sessionState);
        }

        // Check if user already exists with this OIDC connection
        Optional<UserOidcConnectionEntity> existingConnection =
                connectionRepository.findByProviderNameAndExternalUserId(
                        sessionState.getProviderName(), userInfo.getSubject());

        if (existingConnection.isPresent()) {
            // Update last login
            UserOidcConnectionEntity connection = existingConnection.get();
            connection.setLastLoginAt(Instant.now());
            return connection.getUser();
        }

        // Check if user exists with same email
        Optional<UserEntity> existingUser = userService.findByEmail(userInfo.getEmail());

        if (existingUser.isPresent()) {
            UserEntity user = existingUser.get();

            // If auto-link is enabled, automatically link the OIDC account
            if (authConfigurationService.isAutoLinkAccountsEnabled()) {
                log.warn("Auto-linking OIDC account for provider {} and user {}. Ensure this provider is trusted.",
                        sessionState.getProviderName(), user.getId());

                linkOrUpdateConnectionForUser(user, sessionState.getProviderName(), userInfo);
                log.info("Auto-linked {} provider to user {}", sessionState.getProviderName(), user.getId());
                return user;
            }

            // Auto-link disabled - require account linking verification
            // Get existing OIDC connections for this user
            List<String> linkedProviders = connectionRepository.findByUserId(user.getId())
                    .stream()
                    .map(UserOidcConnectionEntity::getProviderName)
                    .collect(Collectors.toList());

            // Generate secure linking token with original user info
            String linkingToken = linkingTokenService.generateLinkingToken(
                    userInfo.getEmail(),
                    sessionState.getProviderName(),
                    sessionState.getStateToken(),
                    userInfo
            );

            // Throw specialized exception with account linking information
            throw new OidcAccountLinkingRequiredException(
                    userInfo.getEmail(),
                    sessionState.getProviderName(),
                    linkingToken,
                    user.getPasswordHash() != null && !user.getPasswordHash().trim().isEmpty(),
                    linkedProviders
            );
        }

        // Create new user with OIDC connection
        if (!authConfigurationService.isOidcRegistrationEnabled()) {
            throw new OidcRegistrationDisabledException("New user registration via OIDC is disabled.");
        }
        return createNewUserWithOidcConnection(userInfo, sessionState.getProviderName());
    }

    private UserEntity createNewUserWithOidcConnection(OidcUserInfo userInfo, String providerName) {
        Role role = adminBootstrapService.determineInitialRole(userInfo.getEmail());

        // Create new user (NULL password for OIDC-only users)
        UserEntity user = UserEntity.builder()
                .email(userInfo.getEmail())
                .fullName(userInfo.getName())
                .role(role)
                .isActive(true)
                .emailVerified(true) // OIDC emails are considered verified
                .passwordHash(null) // NULL password hash for OIDC-only users
                .uiPreferences(userService.initialUiPreferences(null))
                .coverageEnabled(coverageEnabledByDefault)
                .build();

        userService.persist(user);

        // Create OIDC connection (no redundant email storage)
        UserOidcConnectionEntity connection = UserOidcConnectionEntity.builder()
                .userId(user.getId())
                .providerName(providerName)
                .externalUserId(userInfo.getSubject())
                .displayName(userInfo.getName())
                .avatarUrl(userInfo.getPicture())
                .lastLoginAt(Instant.now())
                .build();

        try {
            connectionRepository.persist(connection);
        } catch (jakarta.persistence.PersistenceException e) {
            // Special handling for new user creation: rollback entire transaction
            if (e.getCause() instanceof org.hibernate.exception.ConstraintViolationException) {
                log.error("Race condition during user creation: OIDC connection already exists. " +
                        "Provider: {}, ExternalUserId: {}. Rolling back transaction.",
                        providerName, userInfo.getSubject());
                throw new IllegalArgumentException(
                        "OIDC account already linked during concurrent registration. Please retry.", e);
            }
            throw e;
        }

        return user;
    }

    private UserEntity linkExistingAccount(OidcUserInfo userInfo, OidcSessionStateEntity sessionState) {
        UserEntity user = userService.findById(sessionState.getLinkingUserId())
                .orElseThrow(() -> new IllegalArgumentException("User not found for linking"));

        // Check if this is a verification-for-linking flow (has linking token)
        if (sessionState.getLinkingToken() != null) {
            return handleLinkingVerification(user, userInfo, sessionState);
        }

        // Regular linking flow - link the current provider
        // Check if this OIDC account is already linked to any user
        Optional<UserOidcConnectionEntity> existingConnection =
                connectionRepository.findByProviderNameAndExternalUserId(
                        sessionState.getProviderName(), userInfo.getSubject());

        if (existingConnection.isPresent()) {
            if (!existingConnection.get().getUserId().equals(user.getId())) {
                throw new IllegalArgumentException("This OIDC account is already linked to another user");
            }
            // Already linked to this user - just update last login
            existingConnection.get().setLastLoginAt(Instant.now());
            return user;
        }

        linkOrUpdateConnectionForUser(user, sessionState.getProviderName(), userInfo);
        return user;
    }

    private UserEntity handleLinkingVerification(UserEntity user, OidcUserInfo verifiedUserInfo,
                                                 OidcSessionStateEntity sessionState) {
        // Get the original linking data. A rejected verification consumes the token too: the user starts over.
        OidcLinkingTokenService.LinkingTokenData tokenData = linkingTokenService.validateAndConsumeToken(sessionState.getLinkingToken());
        if (tokenData == null) {
            throw new GeoPulseException(OIDC_ACCOUNT_LINKING_FAILED, "Invalid or expired linking token");
        }

        // The verification proves ownership only if the identity that just signed in is the one already linked to
        // this account; anyone else with an account at the same provider would pass otherwise.
        String verifiedSubject = verifiedUserInfo.getSubject();
        boolean ownsAccount = verifiedSubject != null && !verifiedSubject.isBlank()
                && connectionRepository.findByProviderNameAndExternalUserId(sessionState.getProviderName(), verifiedSubject)
                .map(connection -> connection.getUserId().equals(user.getId()))
                .orElse(false);
        if (!ownsAccount) {
            log.warn("Rejected OIDC account linking for user {}: the {} identity used for verification is not linked to it",
                    user.getId(), sessionState.getProviderName());
            throw new GeoPulseException(OIDC_ACCOUNT_LINKING_FAILED,
                    "Sign in with the " + sessionState.getProviderName() + " account already linked to this account");
        }

        // Link the ORIGINAL provider, not the verification provider.
        linkOrUpdateConnectionForUser(user, tokenData.newProvider(), tokenData.originalUserInfo());
        log.info("Successfully linked {} provider to user {}", tokenData.newProvider(), user.getId());
        return user;
    }

    private String generateSecureRandomString(int length) {
        return CryptoUtils.randomUrlSafeToken(length);
    }

    private String buildAuthorizationUrl(OidcProviderConfiguration provider, String state, String nonce) {
        // Build OAuth2/OIDC authorization URL
        StringBuilder url = new StringBuilder(provider.getAuthorizationEndpoint());
        url.append("?response_type=code");
        url.append("&client_id=").append(provider.getClientId());
        url.append("&redirect_uri=").append(getCallbackUrl());
        url.append("&scope=").append(provider.getScopes().replace(" ", "%20"));
        url.append("&state=").append(state);
        url.append("&nonce=").append(nonce);

        return url.toString();
    }

    private String getEffectiveCallbackBaseUrl() {
        Optional<String> callback = firstConfiguredUrl(settingsService == null
                ? callbackBaseUrl
                : Optional.ofNullable(settingsService.getString("auth.oidc.callback-base-url")));
        if (callback.isPresent()) {
            return callback.get();
        }

        Optional<String> publicBase = firstConfiguredUrl(publicBaseUrl);
        if (publicBase.isPresent()) {
            return publicBase.get();
        }

        Optional<String> legacyUiUrl = firstConfiguredUrl(uiUrl);
        if (legacyUiUrl.isPresent()) {
            return legacyUiUrl.get();
        }

        return "http://localhost:5555";
    }

    private String getCallbackUrl() {
        return getEffectiveCallbackBaseUrl() + "/oidc/callback";
    }

    private Optional<String> firstConfiguredUrl(Optional<String> value) {
        if (value.isEmpty() || value.get().isBlank()) {
            return Optional.empty();
        }

        String first = value.get().split(",")[0].trim();
        if (first.isBlank()) {
            return Optional.empty();
        }
        return Optional.of(first);
    }

    private OidcTokenResponse exchangeCodeForTokens(OidcProviderConfiguration provider, String code) {
        String redirectUri = getCallbackUrl();
        log.debug("Exchanging authorization code for tokens with provider: {}", provider.getName());

        Map<String, String> form = new LinkedHashMap<>();
        form.put("grant_type", "authorization_code");
        form.put("code", code);
        form.put("redirect_uri", redirectUri);
        form.put("client_id", provider.getClientId());
        form.put("client_secret", provider.getClientSecret());

        OidcHttpClient.Response response = oidcHttpClient.postForm(provider.getTokenEndpoint(), form);
        if (response.status() != 200) {
            log.error("Failed to exchange code for token. Provider: {}, status={}",
                    provider.getName(), response.status());
            throw new OidcExchangeCodeException("Failed to exchange authorization code for token. Status: " + response.status());
        }
        return oidcHttpClient.parseJson(response.body(), OidcTokenResponse.class);
    }

    private OidcUserInfo validateAndExtractUserInfo(OidcTokenResponse tokenResponse, OidcProviderConfiguration provider, OidcSessionStateEntity sessionState) {
        try {
            log.debug("Validating ID token from provider: {}", provider.getName());
            // Signature, issuer and audience
            JWTClaimsSet claims = tokenVerifier.verify(tokenResponse.getIdToken(), provider);

            // Expiration
            if (claims.getExpirationTime() == null || Instant.now().isAfter(claims.getExpirationTime().toInstant())) {
                log.error("ID token expired. Provider: {}, Expiration: {}, Now: {}",
                        provider.getName(), claims.getExpirationTime(), Instant.now());
                throw new SecurityException("ID token has expired.");
            }

            // Nonce
            if (sessionState.getNonce() == null || !sessionState.getNonce().equals(claims.getClaim("nonce"))) {
                log.error("ID token nonce mismatch for provider {}", provider.getName());
                throw new SecurityException("ID token nonce mismatch. Possible replay attack.");
            }

            log.debug("ID token validated successfully for provider {}", provider.getName());

            // Extract user info from claims
            String email = claims.getStringClaim("email");
            if (email == null || email.isBlank()) {
                log.warn("ID token missing required 'email' claim for provider: {}", provider.getName());
                throw new SecurityException("ID token missing required 'email' claim");
            }

            return OidcUserInfo.builder()
                    .subject(claims.getSubject())
                    .email(email)
                    .name(claims.getStringClaim("name"))
                    .picture(claims.getStringClaim("picture"))
                    .emailVerified(claims.getBooleanClaim("email_verified"))
                    .sessionId(claims.getStringClaim("sid"))
                    .build();

        } catch (ParseException e) {
            log.error("Failed to read ID token claims: {}", e.getMessage());
            throw new SecurityException("Failed to read ID token claims.", e);
        }
    }

    /**
     * Where the identity provider sends the browser after RP-initiated logout: the GeoPulse login
     * page on the same base URL as the OIDC callback. Providers usually require it to be registered.
     */
    public String getPostLogoutRedirectUrl() {
        return getEffectiveCallbackBaseUrl() + "/login";
    }
}
