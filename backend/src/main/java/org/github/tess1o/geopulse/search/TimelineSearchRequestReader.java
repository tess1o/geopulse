package org.github.tess1o.geopulse.search;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.DeserializationFeature;
import com.fasterxml.jackson.databind.JsonMappingException;
import com.fasterxml.jackson.databind.MapperFeature;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.ObjectReader;
import com.fasterxml.jackson.databind.cfg.CoercionAction;
import com.fasterxml.jackson.databind.cfg.CoercionInputShape;
import com.fasterxml.jackson.databind.type.LogicalType;
import org.github.tess1o.geopulse.search.model.TimelineSearchRequest;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import java.lang.reflect.Type;
import java.util.Map;
import java.util.Objects;
import java.util.function.BiFunction;
import java.util.stream.Collectors;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_TIMELINE_REQUEST;

/** Strict JSON binding shared by REST and the timeline search tools. */
public class TimelineSearchRequestReader implements BiFunction<ObjectMapper, Type, ObjectReader> {
    @Override
    public ObjectReader apply(ObjectMapper mapper, Type type) {
        return create(mapper);
    }

    public static ObjectReader create(ObjectMapper mapper) {
        ObjectMapper strict = mapper.copy();
        strict.setConfig(strict.getDeserializationConfig().without(MapperFeature.ALLOW_COERCION_OF_SCALARS));
        strict.coercionConfigFor(LogicalType.Textual)
                .setCoercion(CoercionInputShape.Integer, CoercionAction.Fail)
                .setCoercion(CoercionInputShape.Float, CoercionAction.Fail)
                .setCoercion(CoercionInputShape.Boolean, CoercionAction.Fail);
        return strict.reader()
                .with(DeserializationFeature.FAIL_ON_NUMBERS_FOR_ENUMS, DeserializationFeature.FAIL_ON_UNKNOWN_PROPERTIES)
                .without(DeserializationFeature.ACCEPT_FLOAT_AS_INT)
                .forType(TimelineSearchRequest.class);
    }

    public static TimelineSearchRequest readArguments(ObjectReader reader, String argumentsJson) {
        try {
            return reader.readValue(argumentsJson == null || argumentsJson.isBlank() ? "{}" : argumentsJson);
        } catch (JsonProcessingException e) {
            throw invalidRequest(e);
        }
    }

    public static GeoPulseException invalidRequest(JsonProcessingException exception) {
        String path = exception instanceof JsonMappingException mapping
                ? mapping.getPath().stream().map(JsonMappingException.Reference::getFieldName)
                        .filter(Objects::nonNull).collect(Collectors.joining("."))
                : "";
        String field = path.isEmpty() ? "request" : path;
        return new GeoPulseException(INVALID_TIMELINE_REQUEST,
                field + " has an invalid value", Map.of("field", field), exception);
    }
}
