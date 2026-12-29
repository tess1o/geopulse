package org.github.tess1o.geopulse.memories.service;

import jakarta.enterprise.context.ApplicationScoped;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.memories.model.HiddenMemoryKind;
import org.github.tess1o.geopulse.memories.model.dto.HiddenMemoryDto;
import org.github.tess1o.geopulse.memories.model.dto.HideMemoryRequest;
import org.github.tess1o.geopulse.memories.repository.HiddenMemoryRepository;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;

import java.time.LocalDate;
import java.util.List;
import java.util.Map;
import java.util.UUID;

import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.HIDDEN_MEMORY_NOT_FOUND;
import static org.github.tess1o.geopulse.shared.api.ApiErrorCode.INVALID_HIDDEN_MEMORY;

/** The rules a user saved to hide memories: hide, list, unhide. */
@ApplicationScoped
public class HiddenMemoriesService {

    static final int MAX_KEY_LENGTH = 2000;
    static final int MAX_LABEL_LENGTH = 500;

    private final HiddenMemoryRepository repository;

    public HiddenMemoriesService(HiddenMemoryRepository repository) {
        this.repository = repository;
    }

    /** A saved rule, and whether this call created it. */
    public record Hidden(HiddenMemoryDto rule, boolean created) {
    }

    public List<HiddenMemoryDto> list(UUID userId) {
        return repository.findByUserId(userId).stream().map(HiddenMemoryDto::from).toList();
    }

    /** Saves the rule; hiding what is already hidden returns the existing rule unchanged. */
    @Transactional
    public Hidden hide(UUID userId, HideMemoryRequest request) {
        HiddenMemoryKind kind = request.kind();
        String key = request.subjectKey() == null ? "" : request.subjectKey().trim();
        String label = request.label() == null ? "" : request.label().trim();
        if (key.isEmpty() || key.length() > MAX_KEY_LENGTH) {
            throw invalid("subjectKey must be 1 to " + MAX_KEY_LENGTH + " characters");
        }
        if (label.isEmpty() || label.length() > MAX_LABEL_LENGTH) {
            throw invalid("label must be 1 to " + MAX_LABEL_LENGTH + " characters");
        }
        validateDates(kind, key, request.dateFrom(), request.dateTo());
        HiddenMemoryRepository.Saved saved = repository.insertIfAbsent(userId, kind, key, label, request.dateFrom(),
                request.dateTo());
        HiddenMemoryDto rule = HiddenMemoryDto.from(repository.findByIdAndUserId(saved.id(), userId).orElseThrow());
        return new Hidden(rule, saved.created());
    }

    @Transactional
    public void unhide(UUID userId, long id) {
        var rule = repository.findByIdAndUserId(id, userId)
                .orElseThrow(() -> new GeoPulseException(HIDDEN_MEMORY_NOT_FOUND, "Hidden memory rule not found",
                        Map.of("id", id)));
        repository.delete(rule);
    }

    /** EVENT and DATES rules carry their local dates, also at the end of their key; other rules carry none. */
    private static void validateDates(HiddenMemoryKind kind, String key, LocalDate from, LocalDate to) {
        if (!kind.hasDates()) {
            if (from != null || to != null) {
                throw invalid(kind + " rules have no dates");
            }
            return;
        }
        if (from == null || to == null) {
            throw invalid(kind + " rules need dateFrom and dateTo");
        }
        if (from.isAfter(to)) {
            throw invalid("dateFrom must not be after dateTo");
        }
        String range = from + "/" + to;
        boolean matches = kind == HiddenMemoryKind.DATES
                ? key.equals("dates:" + range)
                : key.endsWith("@" + range) && key.length() > range.length() + 1;
        if (!matches) {
            throw invalid("subjectKey must end with the rule's dates, " + range);
        }
    }

    private static GeoPulseException invalid(String detail) {
        return new GeoPulseException(INVALID_HIDDEN_MEMORY, detail);
    }
}
