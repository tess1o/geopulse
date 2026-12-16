package org.github.tess1o.geopulse.favorites;

import io.quarkus.runtime.annotations.RegisterForReflection;
import org.github.tess1o.geopulse.favorites.model.*;

@RegisterForReflection(targets = {
        FavoriteLocationType.class,
        FavoriteLocationsDto.class,
        FavoritePointDto.class,
        FavoriteAreaDto.class,
        AreaGeometry.class,
        AddAreaToFavoritesDto.class,
        AddPointToFavoritesDto.class,
        EditFavoriteDto.class,
        FavoriteLocationsDto.class,
        FavoritesEntity.class,
        FavoriteReconcileRequest.class,
        BulkApplyFavoritesDto.class,
        BulkApplyFavoritesDto.Update.class,
        BulkAddFavoritesDto.class,
        BulkAddFavoritesResult.class,
        BulkUpdateFavoritesDto.class,
        BulkUpdateFavoritesResult.class,
        DistinctValuesDto.class,
        BulkApplyFavoritesDto.Operation.class,
        BulkApplyFavoritesDto.OperationType.class,
        FavoriteVersionStatus.class,
        FavoriteVersionDto.class,
        FavoriteHistoryDto.class,
        FavoriteHistoryDto.Gap.class,
        FavoriteMutationResult.class,
        FavoritePeriodDto.class,
        SplitFavoriteDto.class,
        FavoriteHistoryDateDto.class,
        FavoriteRevisionDto.class
})
public class FavoritesNativeConfig {
}
