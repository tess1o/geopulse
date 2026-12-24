package org.github.tess1o.geopulse.shared.api;

import jakarta.ws.rs.container.ResourceInfo;
import org.github.tess1o.geopulse.auth.rest.ApiTokenResource;
import org.github.tess1o.geopulse.user.rest.UserResource;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.shared.api.RealResourceMethods.resourceInfo;
import static org.mockito.Mockito.doReturn;
import static org.mockito.Mockito.mock;

@Tag("unit")
class MatchedRoutePathTest {

    @Test
    void joinsRestRootClassAndMethodPaths() {
        assertThat(MatchedRoutePath.of(resourceInfo(ApiTokenResource.class, "updateToken")))
                .isEqualTo("api/v1/api-tokens/{id}");
        assertThat(MatchedRoutePath.of(resourceInfo(ApiTokenResource.class, "listTokens")))
                .isEqualTo("api/v1/api-tokens");
        // Class path "" and method path "/users/me"
        assertThat(MatchedRoutePath.of(resourceInfo(UserResource.class, "updateProfile")))
                .isEqualTo("api/v1/users/me");
    }

    @Test
    void looksPastGeneratedSubclassesForTheClassPath() {
        ResourceInfo info = resourceInfo(ApiTokenResource.class, "listTokens");
        doReturn(mock(ApiTokenResource.class).getClass()).when(info).getResourceClass();
        assertThat(MatchedRoutePath.of(info)).isEqualTo("api/v1/api-tokens");
    }

    @Test
    void isEmptyWithoutAMatchedResource() {
        assertThat(MatchedRoutePath.of(null)).isEmpty();
        assertThat(MatchedRoutePath.of(mock(ResourceInfo.class))).isEmpty();
    }
}
