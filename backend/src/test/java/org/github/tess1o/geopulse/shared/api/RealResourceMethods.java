package org.github.tess1o.geopulse.shared.api;

import jakarta.ws.rs.container.ResourceInfo;

import java.lang.reflect.Method;
import java.util.Arrays;
import java.util.List;

import static org.mockito.Mockito.doReturn;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * {@link ResourceInfo} for real resource methods. Tests must not declare their own {@code @Path} classes:
 * {@code @QuarkusTest} indexes test sources, so such classes become live endpoints and shadow real routes.
 */
public final class RealResourceMethods {

    private RealResourceMethods() {
    }

    public static ResourceInfo resourceInfo(Class<?> resourceClass, String methodName) {
        List<Method> matches = Arrays.stream(resourceClass.getDeclaredMethods())
                .filter(method -> method.getName().equals(methodName))
                .toList();
        if (matches.size() != 1) {
            throw new IllegalArgumentException(resourceClass.getSimpleName() + "." + methodName
                    + " must exist exactly once, found " + matches.size());
        }
        ResourceInfo info = mock(ResourceInfo.class);
        doReturn(resourceClass).when(info).getResourceClass();
        when(info.getResourceMethod()).thenReturn(matches.getFirst());
        return info;
    }
}
