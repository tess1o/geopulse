package org.github.tess1o.geopulse.shared.openapi;

import org.eclipse.microprofile.openapi.OASFactory;
import org.eclipse.microprofile.openapi.models.OpenAPI;
import org.eclipse.microprofile.openapi.models.Operation;
import org.eclipse.microprofile.openapi.models.PathItem;
import org.eclipse.microprofile.openapi.models.media.Schema;
import org.eclipse.microprofile.openapi.models.parameters.Parameter;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.math.BigDecimal;
import java.util.ArrayList;
import java.util.List;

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

    /** An extension of a method with several responses is also put at each of them. */
    @Test
    void responsesDoNotRepeatTheInternalMarker() {
        Operation operation = operation().responses(OASFactory.createAPIResponses()
                .addAPIResponse("200", OASFactory.createAPIResponse().description("OK").addExtension(ApiExtensions.INTERNAL, true)));
        operation.addExtension(ApiExtensions.INTERNAL, true);

        filter(operation);

        assertThat(operation.getExtension(ApiExtensions.INTERNAL)).isEqualTo(true);
        assertThat(operation.getResponses().getAPIResponse("200").getExtensions()).isNullOrEmpty();
    }

    /** {@code @DefaultValue} is always a text, and {@code "default": "60"} is not valid for an integer. */
    @Test
    void defaultValuesHaveTheTypeOfTheirParameter() {
        Operation operation = operation()
                .addParameter(parameter("minutes", Schema.SchemaType.INTEGER, "60"))
                .addParameter(parameter("ratio", Schema.SchemaType.NUMBER, "0.5"))
                .addParameter(parameter("all", Schema.SchemaType.BOOLEAN, "true"))
                .addParameter(parameter("sort", Schema.SchemaType.STRING, "60"))
                .addParameter(parameter("page", Schema.SchemaType.INTEGER, 1));

        filter(operation);

        assertThat(operation.getParameters()).extracting(p -> p.getSchema().getDefaultValue())
                .containsExactly(60L, new BigDecimal("0.5"), true, "60", 1);
    }

    @Test
    void everyRequestBodyCanBeWrong() {
        Operation patch = operation().requestBody(OASFactory.createRequestBody());
        Operation described = operation().requestBody(OASFactory.createRequestBody());
        described.getResponses().addAPIResponse("400", OASFactory.createAPIResponse().description("Invalid rule"));
        Operation withoutBody = operation();

        filter(patch);
        filter(described);
        filter(withoutBody);

        assertThat(patch.getResponses().getAPIResponse("400").getDescription()).isEqualTo("Bad Request");
        assertThat(described.getResponses().getAPIResponse("400").getDescription()).isEqualTo("Invalid rule");
        assertThat(withoutBody.getResponses().hasAPIResponse("400")).isFalse();
    }

    /** That is what the build makes of {@code Response.ok().build()}, which answers nothing and no JSON. */
    @Test
    void anAnswerWithAnEmptySchemaHasNoContent() {
        Operation operation = operation();
        operation.getResponses().getAPIResponse("200").setContent(OASFactory.createContent()
                .addMediaType("application/json", OASFactory.createMediaType().schema(OASFactory.createSchema())));
        operation.getResponses().addAPIResponse("201", OASFactory.createAPIResponse().content(OASFactory.createContent()
                .addMediaType("application/json", OASFactory.createMediaType().schema(OASFactory.createSchema()
                        .ref("#/components/schemas/CountResponse")))));

        filter(operation);

        assertThat(operation.getResponses().getAPIResponse("200").getContent()).isNull();
        assertThat(operation.getResponses().getAPIResponse("201").getContent().getMediaTypes()).containsKey("application/json");
    }

    /** GeoPulse answers with ApiProblemResponse; the schemas of the library would only confuse readers. */
    @Test
    void schemasOfTheProblemLibraryAreLeftOut() {
        OpenAPI document = document(operation());
        document.setComponents(OASFactory.createComponents()
                .addSchema("HttpProblem", OASFactory.createSchema())
                .addSchema("HttpValidationProblem", OASFactory.createSchema())
                .addSchema("Violation", OASFactory.createSchema())
                .addSchema("ApiProblemResponse", OASFactory.createSchema()));

        new GeoPulseOpenApiFilter().filterOpenAPI(document);

        assertThat(document.getComponents().getSchemas()).containsOnlyKeys("ApiProblemResponse");
    }

    private static Parameter parameter(String name, Schema.SchemaType type, Object defaultValue) {
        return OASFactory.createParameter().name(name).in(Parameter.In.QUERY)
                .schema(OASFactory.createSchema().addType(type).defaultValue(defaultValue));
    }

    private static Operation operation() {
        return OASFactory.createOperation().operationId("test").summary("Test").description("Tests it.")
                .tags(new ArrayList<>(List.of(ApiTags.EXPORT)))
                .responses(OASFactory.createAPIResponses().addAPIResponse("200", OASFactory.createAPIResponse().description("OK")));
    }

    private static OpenAPI document(Operation operation) {
        return OASFactory.createOpenAPI().paths(OASFactory.createPaths()
                .addPathItem("/api/v1/test", OASFactory.createPathItem().POST(operation)));
    }

    private static void filter(Operation operation) {
        new GeoPulseOpenApiFilter().filterOpenAPI(document(operation));
    }
}
