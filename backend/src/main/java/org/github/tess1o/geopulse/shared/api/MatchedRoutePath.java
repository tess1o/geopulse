package org.github.tess1o.geopulse.shared.api;

import jakarta.ws.rs.Path;
import jakarta.ws.rs.container.ResourceInfo;

import java.lang.reflect.Method;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

/**
 * The route template of the resource method that will handle the request, for example
 * {@code api/v1/api-tokens/{tokenId}}: no leading or trailing slash, path parameters left as {@code {name}}.
 *
 * <p>Request filters that decide by path must use this, not the request URI. The router matches a decoded,
 * dot-segment-resolved form of the URI, so {@code /api/homeassistant/%2e%2e/v1/api-tokens} runs
 * {@code POST /api/v1/api-tokens} while its raw path still starts with {@code api/homeassistant}
 * (GHSA-r3m9-95fw-whmm). The template comes from the matched method's {@code @Path} annotations, so the
 * request URI cannot influence it.</p>
 *
 * <p>Only valid in filters that run after matching (not {@code @PreMatching}).</p>
 */
public final class MatchedRoutePath {

    private static final Map<Method, String> CACHE = new ConcurrentHashMap<>();

    private MatchedRoutePath() {
    }

    /**
     * @return the matched route template, or an empty string when no resource method was matched
     */
    public static String of(ResourceInfo resourceInfo) {
        if (resourceInfo == null || resourceInfo.getResourceMethod() == null
                || resourceInfo.getResourceClass() == null) {
            return "";
        }
        Class<?> resourceClass = resourceInfo.getResourceClass();
        return CACHE.computeIfAbsent(resourceInfo.getResourceMethod(), method -> template(resourceClass, method));
    }

    private static String template(Class<?> resourceClass, Method method) {
        Path classPath = classPath(resourceClass);
        Path methodPath = method.getAnnotation(Path.class);
        String joined = ApiPaths.API_V1
                + "/" + (classPath != null ? classPath.value() : "")
                + "/" + (methodPath != null ? methodPath.value() : "");
        String collapsed = joined.replaceAll("/+", "/");
        int start = collapsed.startsWith("/") ? 1 : 0;
        int end = collapsed.endsWith("/") && collapsed.length() > start ? collapsed.length() - 1 : collapsed.length();
        return collapsed.substring(start, end);
    }

    /** {@code @Path} is not inherited, so look past a generated subclass to the resource class itself. */
    private static Path classPath(Class<?> resourceClass) {
        for (Class<?> type = resourceClass; type != null && type != Object.class; type = type.getSuperclass()) {
            Path path = type.getAnnotation(Path.class);
            if (path != null) {
                return path;
            }
        }
        return null;
    }
}
