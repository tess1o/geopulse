package org.github.tess1o.geopulse.shared.openapi;

import org.eclipse.microprofile.openapi.OASFactory;
import org.eclipse.microprofile.openapi.models.OpenAPI;
import org.eclipse.microprofile.openapi.models.Operation;
import org.eclipse.microprofile.openapi.models.PathItem;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import static org.assertj.core.api.Assertions.assertThat;

@Tag("unit")
class GeoPulseOpenApiFilterTest {

    /** The build puts it at the responses when a method has several of them, and the docs website would publish the endpoint. */
    @Test
    void theMarkerOfAnInternalEndpointMovesToTheOperation() {
        Operation operation = OASFactory.createOperation().operationId("createDebugExport").summary("Start a debug export")
                .description("Starts it.").tags(new java.util.ArrayList<>(java.util.List.of(ApiTags.EXPORT)))
                .responses(OASFactory.createAPIResponses().addAPIResponse("200", OASFactory.createAPIResponse().description("Created")));
        operation.getResponses().addExtension(ApiExtensions.INTERNAL, true);
        OpenAPI document = OASFactory.createOpenAPI().paths(OASFactory.createPaths()
                .addPathItem("/api/v1/exports/debug", OASFactory.createPathItem().POST(operation)));

        new GeoPulseOpenApiFilter().filterOpenAPI(document);

        Operation filtered = document.getPaths().getPathItem("/api/v1/exports/debug").getOperations().get(PathItem.HttpMethod.POST);
        assertThat(filtered.getExtension(ApiExtensions.INTERNAL)).isEqualTo(true);
        assertThat(filtered.getResponses().getExtension(ApiExtensions.INTERNAL)).isNull();
        assertThat(filtered.getDescription()).contains("**Internal:**");
    }
}
