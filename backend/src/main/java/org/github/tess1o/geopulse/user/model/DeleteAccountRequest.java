package org.github.tess1o.geopulse.user.model;

import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

/** Confirms the deletion of the signed-in user's own account. */
@Data
@AllArgsConstructor
@NoArgsConstructor
public class DeleteAccountRequest {
    @Schema(description = "The current password. Required when the account has one.", examples = "correct-horse-battery")
    private String password;

    @Schema(description = "The account's email address. Required when the account has no password (single sign-on).",
            examples = "me@example.com")
    private String email;
}
