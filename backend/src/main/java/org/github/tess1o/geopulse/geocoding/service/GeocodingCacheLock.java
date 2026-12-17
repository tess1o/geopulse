package org.github.tess1o.geopulse.geocoding.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;

/** Writers storing geocoding ids must hold the shared lock before reading them, so purge cannot remove a pending reference. */
@ApplicationScoped
public class GeocodingCacheLock {
    private static final long KEY = 0x47504C47454F4341L;

    @Inject EntityManager entityManager;

    @Transactional(Transactional.TxType.MANDATORY)
    public void acquireShared() {
        entityManager.createNativeQuery("SELECT 1 FROM pg_advisory_xact_lock_shared(?1)")
                .setParameter(1, KEY).getSingleResult();
    }

    @Transactional(Transactional.TxType.MANDATORY)
    public void acquireExclusive() {
        entityManager.createNativeQuery("SELECT 1 FROM pg_advisory_xact_lock(?1)")
                .setParameter(1, KEY).getSingleResult();
    }
}
