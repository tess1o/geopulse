package org.github.tess1o.geopulse.favorites.mapper;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.favorites.model.*;
import org.github.tess1o.geopulse.shared.geo.GeoUtils;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.locationtech.jts.geom.Envelope;
import org.locationtech.jts.geom.Point;

import java.time.Instant;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.UUID;
import java.util.stream.Collectors;

@ApplicationScoped
public class FavoriteLocationMapper {

    @Inject
    EntityManager entityManager;

    public FavoritesEntity toEntity(AddPointToFavoritesDto favorite, UUID userId) {
        return FavoritesEntity.builder()
                .user(entityManager.getReference(UserEntity.class, userId))
                .geometry(GeoUtils.createPoint(favorite.getLon(), favorite.getLat()))
                .name(favorite.getName())
                .type(FavoriteLocationType.POINT)
                .validFrom(favorite.getValidFrom())
                .validUntil(favorite.getValidUntil())
                .build();
    }

    public FavoritesEntity toEntity(AddAreaToFavoritesDto favorite, UUID userId) {
        return FavoritesEntity.builder()
                .user(entityManager.getReference(UserEntity.class, userId))
                .geometry(AreaGeometry.resolve(favorite.getGeometry(), favorite.getNorthEastLat(),
                        favorite.getNorthEastLon(),
                        favorite.getSouthWestLat(),
                        favorite.getSouthWestLon()))
                .name(favorite.getName())
                .type(FavoriteLocationType.AREA)
                .validFrom(favorite.getValidFrom())
                .validUntil(favorite.getValidUntil())
                .build();
    }

    public FavoriteLocationsDto toFavoriteLocationDto(List<FavoritesEntity> favorites) {
        List<FavoritePointDto> points = favorites.stream()
                .map(this::toFavoritePointDto)
                .filter(Objects::nonNull)
                .toList();
        List<FavoriteAreaDto> areas = favorites.stream()
                .map(this::toFavoriteAreaDto)
                .filter(Objects::nonNull)
                .toList();
        return new FavoriteLocationsDto(points, areas);
    }

    /**
     * All of a user's favorites with their place in their history: status now, revision and neighbouring versions.
     *
     * @param favorites every version of the histories (a version's neighbours are looked up among them)
     * @param revisions revision of each history
     */
    public FavoriteLocationsDto toFavoriteLocationDto(List<FavoritesEntity> favorites, Map<UUID, Long> revisions,
                                                      Instant now) {
        Map<Long, Neighbours> neighbours = neighbours(favorites);
        FavoriteLocationsDto dto = toFavoriteLocationDto(favorites);
        Map<Long, FavoritesEntity> byId = favorites.stream()
                .collect(Collectors.toMap(FavoritesEntity::getId, favorite -> favorite));
        for (FavoritePointDto point : dto.getPoints()) {
            FavoritesEntity favorite = byId.get(point.getId());
            point.setHistoryRevision(revisions.get(favorite.getHistoryId()));
            point.setStatus(status(favorite, now));
            point.setPredecessorId(neighbours.get(favorite.getId()).predecessorId());
            point.setSuccessorId(neighbours.get(favorite.getId()).successorId());
        }
        for (FavoriteAreaDto area : dto.getAreas()) {
            FavoritesEntity favorite = byId.get(area.getId());
            area.setHistoryRevision(revisions.get(favorite.getHistoryId()));
            area.setStatus(status(favorite, now));
            area.setPredecessorId(neighbours.get(favorite.getId()).predecessorId());
            area.setSuccessorId(neighbours.get(favorite.getId()).successorId());
        }
        return dto;
    }

    /**
     * One history: its versions oldest first and the gaps between them.
     *
     * @param versions all versions of the history
     */
    public FavoriteHistoryDto toHistoryDto(UUID historyId, long revision, List<FavoritesEntity> versions, Instant now) {
        List<FavoritesEntity> ordered = versions.stream().sorted(OLDEST_FIRST).toList();
        Map<Long, Neighbours> neighbours = neighbours(ordered);
        List<FavoriteVersionDto> dtos = new ArrayList<>();
        List<FavoriteHistoryDto.Gap> gaps = new ArrayList<>();
        for (int i = 0; i < ordered.size(); i++) {
            FavoritesEntity version = ordered.get(i);
            Neighbours around = neighbours.get(version.getId());
            boolean area = version.getType() == FavoriteLocationType.AREA;
            Point position = version.getGeometry() instanceof Point point ? point : version.getGeometry().getInteriorPoint();
            dtos.add(new FavoriteVersionDto(version.getId(), version.getType().name(), version.getName(),
                    version.getCity(), version.getCountry(), version.getValidFrom(), version.getValidUntil(),
                    status(version, now), position.getY(), position.getX(),
                    area ? AreaGeometry.from(version.getGeometry()) : null,
                    around.predecessorId(), around.successorId()));
            if (i + 1 < ordered.size()) {
                Instant end = version.getValidUntil();
                Instant nextStart = ordered.get(i + 1).getValidFrom();
                if (end != null && nextStart != null && end.isBefore(nextStart)) {
                    gaps.add(new FavoriteHistoryDto.Gap(end, nextStart));
                }
            }
        }
        return new FavoriteHistoryDto(historyId, revision, dtos, gaps);
    }

    /** Oldest period first: an unbounded start first of all. */
    public static final Comparator<FavoritesEntity> OLDEST_FIRST = Comparator
            .comparing(FavoritesEntity::getValidFrom, Comparator.nullsFirst(Comparator.naturalOrder()))
            .thenComparing(FavoritesEntity::getId);

    public static FavoriteVersionStatus status(FavoritesEntity favorite, Instant now) {
        if (favorite.getValidUntil() != null && !now.isBefore(favorite.getValidUntil())) {
            return FavoriteVersionStatus.PAST;
        }
        if (favorite.getValidFrom() != null && now.isBefore(favorite.getValidFrom())) {
            return FavoriteVersionStatus.SCHEDULED;
        }
        return FavoriteVersionStatus.ACTIVE;
    }

    private record Neighbours(Long predecessorId, Long successorId) {
    }

    private record Boundary(UUID historyId, Instant at) {
    }

    /** For each version, the versions of its history that end where it starts and start where it ends. */
    private static Map<Long, Neighbours> neighbours(List<FavoritesEntity> favorites) {
        Map<Boundary, Long> endingAt = new HashMap<>();
        Map<Boundary, Long> startingAt = new HashMap<>();
        for (FavoritesEntity version : favorites) {
            if (version.getValidUntil() != null) {
                endingAt.putIfAbsent(new Boundary(version.getHistoryId(), version.getValidUntil()), version.getId());
            }
            if (version.getValidFrom() != null) {
                startingAt.putIfAbsent(new Boundary(version.getHistoryId(), version.getValidFrom()), version.getId());
            }
        }
        Map<Long, Neighbours> neighbours = new HashMap<>();
        for (FavoritesEntity version : favorites) {
            Long predecessor = version.getValidFrom() == null ? null
                    : endingAt.get(new Boundary(version.getHistoryId(), version.getValidFrom()));
            Long successor = version.getValidUntil() == null ? null
                    : startingAt.get(new Boundary(version.getHistoryId(), version.getValidUntil()));
            neighbours.put(version.getId(), new Neighbours(predecessor, successor));
        }
        return neighbours;
    }

    public FavoritePointDto toFavoritePointDto(FavoritesEntity favorite) {
        if (favorite.getType() != FavoriteLocationType.POINT ||
                !(favorite.getGeometry() instanceof Point point)) {
            return null;
        }
        return FavoritePointDto.builder()
                .id(favorite.getId())
                .userId(favorite.getUser().getId())
                .name(favorite.getName())
                .longitude(point.getX())
                .latitude(point.getY())
                .type(FavoriteLocationType.POINT.name())
                .city(favorite.getCity())
                .country(favorite.getCountry())
                .validFrom(favorite.getValidFrom())
                .validUntil(favorite.getValidUntil())
                .historyId(favorite.getHistoryId())
                .build();
    }

    public FavoriteAreaDto toFavoriteAreaDto(FavoritesEntity favorite) {
        if (favorite.getType() != FavoriteLocationType.AREA) {
            return null;
        }
        Envelope envelope = favorite.getGeometry().getEnvelopeInternal(); // minX, maxX = lon; minY, maxY = lat

        FavoriteAreaDto dto = new FavoriteAreaDto();
        dto.setId(favorite.getId());
        dto.setNorthEastLat(envelope.getMaxY());
        dto.setNorthEastLon(envelope.getMaxX());
        dto.setSouthWestLat(envelope.getMinY());
        dto.setSouthWestLon(envelope.getMinX());
        dto.setGeometry(AreaGeometry.from(favorite.getGeometry()));
        dto.setLatitude(favorite.getGeometry().getInteriorPoint().getY());
        dto.setLongitude(favorite.getGeometry().getInteriorPoint().getX());
        dto.setName(favorite.getName());
        dto.setUserId(favorite.getUser().getId());
        dto.setType(FavoriteLocationType.AREA.name());
        dto.setCity(favorite.getCity());
        dto.setCountry(favorite.getCountry());
        dto.setValidFrom(favorite.getValidFrom());
        dto.setValidUntil(favorite.getValidUntil());
        dto.setHistoryId(favorite.getHistoryId());

        return dto;
    }
}
