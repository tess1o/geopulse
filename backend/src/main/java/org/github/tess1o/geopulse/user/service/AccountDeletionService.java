package org.github.tess1o.geopulse.user.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.admin.deletion.UserDeletionResponse;
import org.github.tess1o.geopulse.admin.deletion.UserDeletionService;
import org.github.tess1o.geopulse.admin.model.ActionType;
import org.github.tess1o.geopulse.admin.model.TargetType;
import org.github.tess1o.geopulse.admin.service.AuditLogService;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.auth.exceptions.InvalidPasswordException;
import org.github.tess1o.geopulse.user.exceptions.UserNotFoundException;
import org.github.tess1o.geopulse.user.model.DeleteAccountRequest;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;

import java.util.Map;
import java.util.UUID;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.BAD_REQUEST;

/** Users deleting their own account. The deletion itself is the same as an administrator's. */
@ApplicationScoped
public class AccountDeletionService {

    @Inject
    UserRepository userRepository;

    @Inject
    SecurePasswordUtils securePasswordUtils;

    @Inject
    UserDeletionService userDeletionService;

    @Inject
    AuditLogService auditLogService;

    @Transactional
    public UserDeletionResponse deleteOwnAccount(UUID userId, DeleteAccountRequest request, String ipAddress) {
        UserEntity user = userRepository.findById(userId);
        if (user == null) {
            throw new UserNotFoundException("User not found");
        }
        requireConfirmation(user, request);

        UserDeletionResponse deletion = userDeletionService.requestDeletion(userId, userId);
        // No admin id: it would lock the user's row, which a running timeline job may hold for minutes.
        auditLogService.logAction(null, ActionType.USER_DELETION_REQUESTED, TargetType.USER, userId.toString(),
                Map.of("email", user.getEmail(), "requestedByUser", true), ipAddress);
        return deletion;
    }

    private void requireConfirmation(UserEntity user, DeleteAccountRequest request) {
        String passwordHash = user.getPasswordHash();
        if (passwordHash != null && !passwordHash.isBlank()) {
            String password = request == null ? null : request.getPassword();
            if (password == null || password.isEmpty() || !securePasswordUtils.isPasswordValid(password, passwordHash)) {
                throw new InvalidPasswordException("The password is incorrect");
            }
            return;
        }
        String email = request == null ? null : request.getEmail();
        if (email == null || !email.trim().equalsIgnoreCase(user.getEmail())) {
            throw new GeoPulseException(BAD_REQUEST, "The email address is not the one of this account");
        }
    }
}
