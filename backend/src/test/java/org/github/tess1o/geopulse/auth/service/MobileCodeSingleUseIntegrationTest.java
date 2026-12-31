package org.github.tess1o.geopulse.auth.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import io.agroal.api.AgroalDataSource;
import org.github.tess1o.geopulse.testsupport.OtherSession;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;

import java.util.concurrent.Executors;

import static org.assertj.core.api.Assertions.assertThat;

/** A code to sign in on a phone is good for one session, also when two devices send it at the same moment. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class MobileCodeSingleUseIntegrationTest {

    @Inject MobileDeepLinkService links;
    @Inject TestUserFactory users;
    @Inject AgroalDataSource dataSource;

    @Test
    void twoRequestsAtOnceGetOneSession() throws Exception {
        var user = users.createUser("mobile-code").userId();
        String code = links.generateAuthenticationLink(user).getCode();
        try (var executor = Executors.newFixedThreadPool(2); var other = new OtherSession(dataSource)) {
            other.lock("SELECT id FROM mobile_auth_codes WHERE code = ? FOR UPDATE", code);
            var first = executor.submit(() -> links.consumeAuthenticationCode(code));
            var second = executor.submit(() -> links.consumeAuthenticationCode(code));
            other.awaitBlocked(2);
            other.commit();

            assertThat(first.get().isPresent()).isNotEqualTo(second.get().isPresent());
        }
        assertThat(links.consumeAuthenticationCode(code)).isEmpty();
    }
}
