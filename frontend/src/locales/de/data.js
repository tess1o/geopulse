export default {
    "tables": {
        "exportCsv": "CSV exportieren",
        "exportDisabledDemo": "Der Export ist im Demo-Modus deaktiviert",
        "durationPlaceholder": "Dauer",
        "distancePlaceholder": "Distanz",
        "transportPlaceholder": "Fortbewegungsart",
        "searchLocations": "Orte durchsuchen …",
        "searchOriginsDestinations": "Start und Ziel durchsuchen …",
        "viewDetails": "Details ansehen",
        "details": "Details",
        "edit": "Bearbeiten",
        "why": "Warum",
        "editMovementType": "Fortbewegungsart bearbeiten",
        "whyClassification": "Warum diese Einstufung?",
        "setManually": "Manuell festgelegt",
        "setTransportManually": "Fortbewegungsart manuell festlegen",
        "manual": "Manuell",
        "notAvailable": "–",
        "start": "Start",
        "end": "Ende",
        "coords": "Koord.",
        "viewPlaceDetails": "Ortsdetails ansehen",
        "unknownLocation": "Unbekannter Ort",
        "unknownOrigin": "Unbekannter Start",
        "unknownDestination": "Unbekanntes Ziel",
        "routeTo": "{origin} nach {destination}",
        "dataGaps": {
            "sectionTitle": "Datenlücken",
            "exportTooltip": "Datenlücken als CSV exportieren",
            "count": "{count} Lücken",
            "startTimeHeader": "Beginn",
            "endTimeHeader": "Ende",
            "durationHeader": "Dauer",
            "title": "Datenlücke",
            "noDataTitle": "Keine Datenlücken gefunden",
            "noDataMessage": "Super! Für den gewählten Zeitraum und die Filter gibt es keine Datenlücken. Deine GPS-Aufzeichnung scheint gut zu funktionieren.",
            "durationOptions": {
                "lessThan1Hour": "Unter 1 Stunde",
                "oneToTwoHours": "1–2 Stunden",
                "twoToEightHours": "2–8 Stunden",
                "moreThan8Hours": "Über 8 Stunden"
            }
        },
        "stays": {
            "title": "Aufenthalte",
            "exportTooltip": "Aufenthalte als CSV exportieren",
            "count": "{count} Aufenthalte",
            "startTimeHeader": "Beginn",
            "endTimeHeader": "Ende",
            "durationHeader": "Dauer",
            "locationHeader": "Ort",
            "coordinatesHeader": "Koordinaten",
            "actionsHeader": "Aktionen",
            "noDataTitle": "Keine Aufenthalte gefunden",
            "noDataMessage": "Für den gewählten Zeitraum und die Filter gibt es keine Aufenthalte.",
            "durationOptions": {
                "lessThan1Hour": "Unter 1 Stunde",
                "oneToFourHours": "1–4 Stunden",
                "fourToEightHours": "4–8 Stunden",
                "moreThan8Hours": "Über 8 Stunden"
            }
        },
        "trips": {
            "title": "Strecken",
            "exportTooltip": "Strecken als CSV exportieren",
            "count": "{count} Strecken",
            "startTimeHeader": "Beginn",
            "endTimeHeader": "Ende",
            "durationHeader": "Dauer",
            "originHeader": "Start",
            "destinationHeader": "Ziel",
            "distanceHeader": "Distanz",
            "transportHeader": "Fortbewegung",
            "actionsHeader": "Aktionen",
            "noDataTitle": "Keine Strecken gefunden",
            "noDataMessage": "Für den gewählten Zeitraum und die Filter gibt es keine Strecken.",
            "distanceOptionsKm": {
                "lessThan1": "Unter 1 km",
                "oneToTen": "1–10 km",
                "tenToFifty": "10–50 km",
                "moreThanFifty": "Über 50 km"
            },
            "distanceOptionsMiles": {
                "lessThan1": "Unter 1 Meile",
                "oneToTen": "1–10 Meilen",
                "tenToFifty": "10–50 Meilen",
                "moreThanFifty": "Über 50 Meilen"
            }
        },
        "filtersDefault": {
            "durationOptions": {
                "lessThan1Hour": "Unter 1 Stunde",
                "oneToSixHours": "1–6 Stunden",
                "sixPlusHours": "Ab 6 Stunden"
            },
            "distanceOptions": {
                "lessThan1Km": "Unter 1 km",
                "oneToTenKm": "1–10 km",
                "tenPlusKm": "Ab 10 km"
            }
        }
    },
    "debugExport": {
        "pageTitle": "Debug-Datenexport",
        "pageDescription": "Exportiere deine GPS-Daten mit verschobenen Koordinaten, um Probleme mit der Zeitleiste zu untersuchen, ohne deinen Standort preiszugeben",
        "privacyTitle": "Datenschutz",
        "privacyDescription": "Alle GPS-Koordinaten werden um einen festen Wert nach Osten oder Westen verschoben, um deine Privatsphäre zu schützen. Abstände, Geschwindigkeiten und Formen bleiben genau gleich, sodass sich deine Zeitleiste exakt nachbilden lässt. Deine echten Koordinaten stehen nicht im Export.",
        "demoDisabledMessage": "Demo-Modus: Der Debug-Datenexport ist deaktiviert. Das Formular ist schreibgeschützt, weil diese Aktionen in der öffentlichen Demo gesperrt sind.",
        "sectionTitle": "Export einrichten",
        "timeRangeLabel": "Zeitraum",
        "startDatePlaceholder": "Startdatum",
        "endDatePlaceholder": "Enddatum",
        "dateRangeSeparator": "bis",
        "timeRangeHelp": "Der Export umfasst ganze Tage in deiner Zeitzone (00:00:00 bis 23:59:59), damit keine Daten fehlen.",
        "coordinateShiftLabel": "Koordinatenverschiebung (Längengrade)",
        "generateNewShift": "Neue zufällige Verschiebung erzeugen",
        "longitudeShiftLabel": "Verschiebung des Längengrads",
        "longitudeShiftPlaceholder": "z. B. 45.678901",
        "shiftHelp": "Eine zufällige Verschiebung wurde automatisch erzeugt. Du kannst sie neu erzeugen oder von Hand ändern. Alle Koordinaten wandern um denselben Betrag nach Osten oder Westen. Der Breitengrad bleibt immer gleich, weil sich sonst Abstände ändern und die Zeitleiste nicht mehr nachbilden ließe.",
        "issueLabel": "Was stimmt nicht?",
        "issuePlaceholder": "Zum Beispiel: Am Dienstag fehlt die Strecke nach Hause; ich war bis 18:00 im Büro und um 18:40 zu Hause.",
        "issueTimeLabel": "Wann ist es passiert? (optional)",
        "issueTimePlaceholder": "Datum und Uhrzeit des Problems",
        "issueHelp": "Beschreibe, was du erwartet hast und was die Zeitleiste zeigt. Text und Zeitpunkt kommen mit in den Export, damit der Entwickler genau weiß, wo er hinschauen muss.",
        "exportInProgress": "Debug-Export wird vorbereitet …",
        "formatLabel": "Debug-Export",
        "exportOptionsLabel": "Exportoptionen",
        "includeConfiguration": "Zeitleisten-Konfiguration einschließen",
        "includeConfigurationHelp": "Mit der Konfiguration lässt sich die Zeitleiste mit genau denselben Parametern neu erstellen.",
        "includeTimeline": "Meine aktuelle Zeitleiste einschließen",
        "includeTimelineHelp": "Deine Aufenthalte, Strecken und Datenlücken, wie du sie jetzt siehst. So lässt sich die neu erstellte Zeitleiste mit deiner vergleichen.",
        "exportButton": "Debug-Daten exportieren",
        "exportFailedLabel": "Export fehlgeschlagen",
        "whatWillBeExportedTitle": "Was wird exportiert?",
        "zipDescription": "Der Export erzeugt eine ZIP-Datei mit:",
        "items": {
            "metadata": "Export-Metadaten (Zeitraum, Anzahlen, Version)",
            "gpsData": "Alle GPS-Punkte im OwnTracks-Format mit verschobenen Koordinaten",
            "timelineConfig": "Deine vollständige Zeitleisten-Konfiguration (falls ausgewählt)",
            "favoriteLocations": "Anonymisierte Favoriten mit verschobenen Koordinaten",
            "favoriteAreas": "Anonymisierte Favoritenbereiche mit verschobenen Grenzen",
            "reverseGeocoding": "Anonymisierte Orte, denen deine Aufenthalte zugeordnet wurden, mit verschobenen Koordinaten",
            "timeline": "Deine aktuelle Zeitleiste mit anonymisierten Ortsnamen (falls ausgewählt)"
        },
        "privacyNote": "Alle Koordinaten werden um denselben Wert verschoben. Ortsnamen werden anonymisiert (z. B. wird aus „Zuhause“ „Ort 1“, aus Adressen „Platz 1“). So bleibt die Struktur der Zeitleiste erhalten, deine Privatsphäre aber geschützt. Der Export kann ein paar Stunden vor und nach dem gewählten Zeitraum enthalten, damit früher begonnene Aufenthalte vollständig bleiben. Die Werte der Verschiebung sind zum Schutz deiner Privatsphäre NICHT im Export enthalten.",
        "validation": {
            "selectDates": "Bitte wähle Start- und Enddatum",
            "startBeforeEnd": "Das Startdatum muss vor dem Enddatum liegen",
            "startNotFuture": "Das Startdatum darf nicht in der Zukunft liegen",
            "enterShift": "Bitte erzeuge eine Koordinatenverschiebung oder gib sie ein"
        },
        "demoToast": "Der Debug-Datenexport ist im Demo-Modus deaktiviert.",
        "exportSuccessSummary": "Export erfolgreich",
        "exportSuccessDetail": "Die Debug-Daten wurden als ZIP-Datei heruntergeladen",
        "exportFailedFallback": "Debug-Daten konnten nicht exportiert werden"
    },
    "debugImport": {
        "pageTitle": "Debug-Daten importieren",
        "pageDescription": "GPS-Daten und Zeitleisten-Konfiguration aus einer ZIP-Datei eines Debug-Exports importieren",
        "importantTitle": "Wichtig",
        "importantDescription": "Dieser Import ist zur Fehlersuche gedacht. Er importiert verschobene GPS-Daten, anonymisierte Favoriten, zugeordnete Orte, manuelle Korrekturen und die Zeitleisten-Konfiguration. Standardmäßig löscht er vorher alle deine vorhandenen Daten, auch Favoriten. Nutze dafür ein eigenes Konto.",
        "sectionTitle": "ZIP-Datei des Debug-Exports hochladen",
        "uploadPromptText": "Klicke zum Auswählen oder ziehe eine ZIP-Datei hierher",
        "uploadHint": "Nur .zip-Dateien aus einem Debug-Export werden akzeptiert",
        "remove": "Entfernen",
        "importOptionsLabel": "Importoptionen",
        "clearExistingData": "Vorhandene Daten vor dem Import löschen",
        "clearExistingDataHelp": "Löscht vor dem Import alle deine GPS-Punkte, Zeitleistendaten und Favoriten. Empfohlen für die Fehlersuche in einem frischen Konto.",
        "updateTimelineConfig": "Zeitleisten-Konfiguration übernehmen",
        "updateTimelineConfigHelp": "Ersetzt deine aktuellen Zeitleisten-Einstellungen durch die Konfiguration aus der ZIP-Datei. Nötig, um genau dieselbe Zeitleiste zu erhalten.",
        "updateTimezone": "Zeitzone aus dem Export übernehmen",
        "updateTimezoneHelp": "Stellt deine Zeitzone auf die der exportierenden Person, damit die Tage in der Zeitleiste zur selben Zeit beginnen und enden.",
        "importInProgress": "Import läuft, Zeitleiste wird neu erstellt …",
        "importButton": "Debug-Daten importieren",
        "importFailedLabel": "Import fehlgeschlagen",
        "whatWillBeImportedTitle": "Was wird importiert?",
        "zipDescription": "Die ZIP-Datei sollte diese Dateien aus einem Debug-Export enthalten:",
        "items": {
            "metadata": "Export-Metadaten und Prüfinformationen",
            "gpsData": "GPS-Punkte mit verschobenen Koordinaten",
            "timelineConfig": "Einstellungen zur Erstellung der Zeitleiste",
            "favoriteLocations": "Anonymisierte Favoriten",
            "favoriteAreas": "Anonymisierte Favoritenbereiche",
            "reverseGeocoding": "Anonymisierte Orte, denen die Aufenthalte zugeordnet wurden",
            "timelineOverrides": "Manuelle Korrekturen an der Zeitleiste",
            "timeline": "Die Zeitleiste, wie die Person sie gesehen hat, zum Vergleich mit der neu erstellten"
        },
        "importNote": "Nach dem Import wird die Zeitleiste aus den importierten Daten neu erstellt und mit der Zeitleiste verglichen, die die Person gesehen hat.",
        "report": {
            "title": "Importbericht",
            "openTimeline": "In der Zeitleiste öffnen",
            "summary": {
                "match": {
                    "title": "Zeitleiste nachgebildet",
                    "text": "Alle {matching} Aufenthalte, Strecken und Datenlücken im exportierten Zeitraum stimmen mit dem überein, was die Person gesehen hat."
                },
                "differs": {
                    "title": "Zeitleiste weicht ab",
                    "text": "Im Vergleich zu dem, was die Person gesehen hat: {matching} Ereignisse stimmen überein, {different} weichen ab, {missing} fehlen und {extra} sind neu."
                },
                "unavailable": {
                    "title": "Nichts zu vergleichen",
                    "text": "Der Export enthält die Zeitleiste der Person nicht, daher kann die neu erstellte Zeitleiste nicht damit verglichen werden."
                }
            },
            "issueTitle": "Gemeldetes Problem",
            "warningsTitle": "Zu prüfen",
            "comparisonTitle": "Zeitleiste der Person vs. neu erstellte Zeitleiste",
            "comparisonWhyHelp": "Bei abweichenden Ereignissen steht auf jeder Seite, warum die Zeitleisten-Engine des jeweiligen Servers sie so erstellt hat.",
            "comparisonHelp": "Ereignisse von {from} bis {to} in der Zeitzone der Person. Ereignisse werden gepaart, wenn sie zum selben Zeitpunkt beginnen.",
            "columns": {
                "status": "Status",
                "event": "Ereignis",
                "expected": "Gesehen",
                "actual": "Neu erstellt"
            },
            "status": {
                "MATCH": "Gleich",
                "DIFFERENT": "Abweichend",
                "MISSING": "Fehlt",
                "EXTRA": "Neu"
            },
            "eventType": {
                "STAY": "Aufenthalt",
                "TRIP": "Strecke",
                "GAP": "Datenlücke"
            },
            "ongoing": "läuft noch",
            "detailsTitle": "Details zum Export",
            "details": {
                "exportVersion": "Exportformat",
                "appVersions": "GeoPulse-Version (Person → dieser Server)",
                "exportDate": "Exportiert am",
                "timezone": "Zeitzone der Person",
                "applied": "übernommen",
                "notApplied": "nicht übernommen",
                "requestedRange": "Angefragter Zeitraum",
                "exportedRange": "Exportierter Zeitraum",
                "imported": "Importiert",
                "importedValue": "{gpsPoints} GPS-Punkte, {favoriteLocations} Favoriten, {favoriteAreas} Favoritenbereiche, {geocodingLocations} Orte",
                "timelineSettings": "Zeitleisten-Einstellungen",
                "water": "Booterkennung",
                "waterValue": "{count} GPS-Punkte enthalten die Wasser-Einstufung der Person"
            },
            "timelineStatusTitle": "Zustand der Zeitleiste der Person",
            "timelineStatus": {
                "lastBuilt": "Zuletzt erstellt",
                "pointsAfterBuild": "Danach empfangene GPS-Punkte",
                "pendingRebuild": "Ausstehende Neuberechnung",
                "pendingFrom": "ab {from}, {attempts} fehlgeschlagene Versuche",
                "none": "keine"
            },
            "campaigns": {
                "reason": "Neuberechnung",
                "status": "Status",
                "completed": "Abgeschlossen"
            },
            "gpsSourcesTitle": "GPS-Quellen der Person",
            "gpsSourcesHelp": "Punkte, die diese Filter verworfen haben, wurden nie gespeichert und sind daher auch nicht im Export.",
            "gpsSources": {
                "source": "Quelle",
                "accuracyFilter": "Genauigkeitsfilter",
                "duplicateDetection": "Duplikaterkennung",
                "accuracyValue": "an: ungenauer als {accuracy} m oder schneller als {speed} km/h wird verworfen",
                "duplicateValue": "an: innerhalb von {minutes} Min.",
                "off": "aus",
                "inactive": "inaktiv"
            },
            "warnings": {
                "TIMELINE_DIFFERS": "Die neu erstellte Zeitleiste weicht von der gesehenen ab: {different} abweichende, {missing} fehlende, {extra} neue Ereignisse.",
                "TIMELINE_STALE": "{points} GPS-Punkte kamen an, nachdem die Zeitleiste der Person zuletzt erstellt wurde. Die Person hat also vielleicht eine veraltete Zeitleiste gesehen.",
                "REBUILD_FAILING": "Die Neuberechnung der Zeitleiste der Person ab {from} schlägt immer wieder fehl: {error}",
                "REBUILD_PENDING": "Eine Neuberechnung der Zeitleiste der Person ab {from} stand noch aus. Die Person hat also vielleicht eine veraltete Zeitleiste gesehen.",
                "APP_VERSION_DIFFERS": "Der Export stammt von GeoPulse {exporterVersion}, dieser Server läuft mit {importerVersion}. Eine Abweichung kann schon behoben oder neu sein.",
                "GPS_FILTERS_ACTIVE": "Die GPS-Quellen der Person filtern Punkte. Verworfene Punkte sind nicht im Export, das kann einen fehlenden Aufenthalt oder eine fehlende Strecke erklären.",
                "WATER_DATASET_MISSING": "Auf diesem Server sind keine Gewässerdaten geladen, daher lassen sich Bootsfahrten nicht wie bei der Person erkennen.",
                "WATER_FLAGS_NOT_EXPORTED": "Der Server der Person hatte keine Gewässerdaten, die Booterkennung lief dort also auch nicht.",
                "OLD_EXPORT_FORMAT": "Dieser Export nutzt das ältere Format {version}: Es fehlen Zeitstempel in Millisekunden, zugeordnete Orte und manuelle Korrekturen. Kleine Abweichungen sind daher zu erwarten.",
                "TIMELINE_CONFIG_NOT_APPLIED": "Die Zeitleisten-Einstellungen aus dem Export wurden nicht übernommen, dieser Server hat seine eigenen verwendet.",
                "TIMELINE_CONFIG_NOT_IN_EXPORT": "Der Export enthält die Zeitleisten-Einstellungen der Person nicht, dieser Server hat seine eigenen verwendet.",
                "EXISTING_DATA_KEPT": "Vorhandene Daten wurden behalten. Andere GPS-Punkte haben die neu erstellte Zeitleiste also vielleicht verändert.",
                "TIMELINE_NOT_IN_EXPORT": "Der Export enthält die Zeitleiste der Person nicht. Bitte um einen neuen Export mit „Meine aktuelle Zeitleiste einschließen“."
            }
        },
        "invalidFileSummary": "Ungültige Datei",
        "invalidFileDetail": "Bitte wähle eine ZIP-Datei",
        "importSuccessSummary": "Import erfolgreich",
        "importSuccessDetail": "Die Debug-Daten wurden importiert und die Zeitleiste neu erstellt. Den Bericht findest du unten.",
        "importFailedFallback": "Debug-Daten konnten nicht importiert werden"
    },
    "exportImportPage": {
        "pageTitle": "Datenexport & -import",
        "pageDescription": "Exportiere deine GeoPulse-Daten als Sicherung oder importiere früher exportierte Daten",
        "demoDisabledMessage": "Demo-Modus: Export und Import sind deaktiviert, damit der gemeinsame Demo-Datensatz stabil bleibt.",
        "bannerTitle": "Datensicherheit & Datenschutz",
        "bannerDescription": "Exportdateien werden nicht auf dem Server gespeichert. Lade sie herunter, bevor du diese Seite verlässt.",
        "exportTab": "Daten exportieren",
        "importTab": "Daten importieren"
    },
    "dataTypes": {
        "rawgps": {
            "label": "GPS-Rohdaten",
            "description": "Alle deine Standortpunkte mit Zeitstempel und Genauigkeit"
        },
        "favorites": {
            "label": "Favoriten",
            "description": "Deine gespeicherten Lieblingsorte und -bereiche"
        },
        "reversegeocodinglocation": {
            "label": "Daten der Rückwärts-Geocodierung",
            "description": "Adressen und Ortsnamen zu deinen Standorten"
        },
        "locationsources": {
            "label": "Standortquellen",
            "description": "Deine eingerichteten GPS-Tracking-Apps und Endpunkte"
        },
        "userinfo": {
            "label": "Benutzerdaten",
            "description": "Dein Profil und deine Einstellungen (ohne sensible Daten)"
        },
        "timelinelabels": {
            "label": "Zeitleisten-Labels",
            "description": "Zeitleisten-Labels und ihre Zeiträume"
        },
        "timelineoverrides": {
            "label": "Zeitleisten-Korrekturen",
            "description": "Manuelle Korrekturen an Fortbewegungsart und Datenlücken"
        },
        "timelineedits": {
            "label": "Zeitleistenänderungen",
            "description": "Deine rückgängig machbaren Änderungen an Orten, Zeiten, Fortbewegungsarten und der Struktur der Zeitleiste"
        },
        "tripworkspace": {
            "label": "Reisepläne",
            "description": "Reisen, Pläne, Notizen und Mitwirkende"
        },
        "notificationtemplates": {
            "label": "Benachrichtigungsvorlagen",
            "description": "Vorlagen für Geofence-Benachrichtigungen"
        },
        "geofencing": {
            "label": "Geofences",
            "description": "Geofence-Regeln und überwachte Personen"
        },
        "notes": {
            "label": "Zeitleisten-Notizen",
            "description": "GeoPulse-Notizen zu Orten und Tagen in der Zeitleiste"
        },
        "weathersamples": {
            "label": "Wetterdaten",
            "description": "Abgerufene Wetterbeobachtungen im gewählten Zeitraum"
        },
        "mapmatching": {
            "label": "Kartenabgleich",
            "description": "Zwischenspeicher der angepassten Routen für Strecken in der Zeitleiste"
        },
        "friends": {
            "label": "Freunde",
            "description": "Freundschaftsbeziehungen (jeweils in eine Richtung)"
        },
        "friendpermissions": {
            "label": "Freigaben für Freunde",
            "description": "Freigaben für Zeitleiste und Live-Standort"
        },
        "statistics": {
            "label": "Statistiken"
        },
        "mapmatchingImportDescription": "Stellt den Zwischenspeicher der angepassten Routen für Strecken in der Zeitleiste wieder her"
    },
    "jobStatus": {
        "processing": "Wird verarbeitet",
        "validating": "Wird geprüft",
        "completed": "Abgeschlossen",
        "failed": "Fehlgeschlagen"
    },
    "exportTab": {
        "formatSectionTitle": "Exportformat",
        "deselectAll": "Keine auswählen",
        "selectAll": "Alle auswählen",
        "selectDataTypesTitle": "Datentypen auswählen",
        "timelineDataLabel": "Zeitleistendaten:",
        "timelineDataNote": "Werden nach dem Import automatisch aus deinen GPS-Daten neu erstellt",
        "owntracksOptionsTitle": "OwnTracks-Exportoptionen",
        "owntracksOcatLabel": "Offizielles Recorder-Format",
        "owntracksOcatDescription": "JSON-Objekt mit den Feldern count und locations, kompatibel mit OwnTracks-ocat-Exporten",
        "owntracksArrayLabel": "Altes GeoPulse-Array",
        "owntracksArrayDescription": "JSON-Array mit Standortnachrichten wie in älteren GeoPulse-OwnTracks-Exporten",
        "gpxOptionsTitle": "GPX-Exportoptionen",
        "gpxSingleLabel": "Eine GPX-Datei",
        "gpxSingleDescription": "Eine GPX-Datei mit allen Tracks (GPS-Rohdaten + Strecken) und Wegpunkten (Aufenthalte)",
        "gpxZipLabel": "ZIP-Archiv",
        "gpxZipDescription": "Mehrere GPX-Dateien in einem ZIP-Archiv",
        "gpxZipGroupingTitle": "Gruppierung im ZIP",
        "gpxGroupIndividualLabel": "Einzeln (eine Datei pro Strecke/Aufenthalt)",
        "gpxGroupIndividualDescription": "Jede Strecke und jeder Aufenthalt bekommt eine eigene GPX-Datei",
        "gpxGroupDailyLabel": "Täglich (eine Datei pro Tag)",
        "gpxGroupDailyDescription": "Alle Strecken und Aufenthalte eines Tages in einer GPX-Datei",
        "csvDocsTitle": "CSV-Exportformat",
        "csvInfoText": "Der CSV-Export enthält alle GPS-Punkte im gewählten Zeitraum mit diesen Feldern:",
        "csvFieldsTitle": "Exportfelder",
        "csvFields": {
            "timestamp": "ISO-8601-Format (UTC)",
            "latitude": "Dezimalgrad",
            "longitude": "Dezimalgrad",
            "accuracy": "GPS-Genauigkeit in Metern (falls vorhanden)",
            "velocity": "Geschwindigkeit in km/h (falls vorhanden)",
            "altitude": "Höhe in Metern (falls vorhanden)",
            "battery": "Akkustand in Prozent (falls vorhanden)",
            "deviceId": "Gerätekennung (falls vorhanden)",
            "sourceType": "Art der Datenquelle"
        },
        "csvExampleTitle": "Beispielausgabe",
        "formats": {
            "geopulse": {
                "label": "GeoPulse",
                "description": "Eigenes GeoPulse-Format mit allen Datentypen"
            },
            "owntracks": {
                "label": "OwnTracks",
                "description": "Kompatibel mit dem OwnTracks-Format (nur GPS-Daten)"
            },
            "geojson": {
                "label": "GeoJSON",
                "description": "Standard-GeoJSON, kompatibel mit GIS-Programmen (nur GPS-Daten)"
            },
            "gpx": {
                "label": "GPX",
                "description": "GPS Exchange Format mit Tracks und Wegpunkten (kompatibel mit GPXSee, QGIS, Garmin)"
            },
            "csv": {
                "label": "CSV",
                "description": "Kommagetrennte Werte, kompatibel mit Excel und Analyseprogrammen (nur GPS-Daten)"
            }
        },
        "dateRangeTitle": "Zeitraum",
        "startDateLabel": "Startdatum",
        "startDatePlaceholder": "Startdatum wählen",
        "endDateLabel": "Enddatum",
        "endDatePlaceholder": "Enddatum wählen",
        "last30Days": "Letzte 30 Tage",
        "last90Days": "Letzte 90 Tage",
        "lastYear": "Letztes Jahr",
        "allTime": "Gesamter Zeitraum",
        "startExport": "Export starten",
        "demoDisabledNote": "Der Export ist im Demo-Modus deaktiviert. Der Demo-Datensatz wird regelmäßig zurückgesetzt und kann nicht exportiert werden.",
        "currentJobTitle": "Aktueller Export",
        "formatLabel": "Format:",
        "dataTypesLabel": "Datentypen:",
        "dateRangeLabel": "Zeitraum:",
        "progressLabel": "Fortschritt:",
        "download": "Herunterladen",
        "downloadsDisabledDemo": "Downloads sind im Demo-Modus deaktiviert",
        "downloadExportTooltip": "Export herunterladen",
        "delete": "Löschen",
        "deleteExportsDisabledDemo": "Exporte löschen ist im Demo-Modus deaktiviert",
        "deleteExportTooltip": "Export löschen",
        "exportHistoryTitle": "Letzte Exporte",
        "refresh": "Aktualisieren",
        "noExportJobs": "Keine Exporte gefunden",
        "exportExpired": "Export ist abgelaufen",
        "allTimeLabel": "Gesamter Zeitraum",
        "demoToast": "Der Export ist im Demo-Modus deaktiviert.",
        "exportStartedSummary": "Export gestartet",
        "exportStartedDetail": "Dein Export wurde angelegt und wird verarbeitet",
        "exportFailedSummary": "Export fehlgeschlagen",
        "exportFailedFallback": "Export konnte nicht gestartet werden",
        "downloadStartedSummary": "Download gestartet",
        "downloadStartedDetail": "Der Download deiner Exportdatei hat begonnen",
        "downloadFailedSummary": "Download fehlgeschlagen",
        "downloadFailedFallback": "Exportdatei konnte nicht heruntergeladen werden",
        "deleteExportConfirmMessage": "Möchtest du diesen Export wirklich löschen? Das lässt sich nicht rückgängig machen.",
        "deleteExportConfirmHeader": "Export löschen",
        "exportDeletedSummary": "Export gelöscht",
        "exportDeletedDetail": "Der Export wurde gelöscht",
        "deleteFailedSummary": "Löschen fehlgeschlagen",
        "deleteFailedFallback": "Export konnte nicht gelöscht werden",
        "refreshFailedSummary": "Aktualisieren fehlgeschlagen",
        "refreshFailedFallback": "Exporte konnten nicht aktualisiert werden",
        "exportNotReady": "Der Export ist noch nicht zum Herunterladen bereit",
        "exportFailedUnknown": "Der Export ist aus unbekanntem Grund fehlgeschlagen.",
        "jobRunningHint": "Du kannst diese Seite verlassen, während der Export läuft. Du bekommst eine Benachrichtigung, sobald er fertig ist.",
        "availableUntil": "Verfügbar bis {time}",
        "downloaded": "Heruntergeladen",
        "sizeLabel": "Größe:"
    },
    "importTab": {
        "formatSectionTitle": "Importformat",
        "selectFileTitle": "Importdatei auswählen",
        "dropZonePrompt": "Klicke zum Auswählen oder ziehe eine Datei hierher",
        "removeFile": "Entfernen",
        "uploadDisabledDemo": "Das Hochladen von Dateien ist im Demo-Modus deaktiviert.",
        "onlyFormatFilesSupported": "Nur {label}-Dateien ({extensions}) werden unterstützt",
        "csvSpecTitle": "CSV-Formatbeschreibung",
        "downloadCsvTemplate": "CSV-Vorlage herunterladen",
        "requiredFieldsTitle": "Pflichtfelder",
        "requiredFields": {
            "timestamp": "ISO-8601-Format (z. B. 2024-01-15T10:30:00Z)",
            "latitude": "Dezimalgrad, -90 bis 90",
            "longitude": "Dezimalgrad, -180 bis 180"
        },
        "optionalFieldsTitle": "Optionale Felder",
        "optionalFields": {
            "accuracy": "GPS-Genauigkeit in Metern",
            "velocity": "Geschwindigkeit in km/h",
            "altitude": "Höhe in Metern",
            "battery": "Akkustand in Prozent (0–100)",
            "deviceId": "Gerätekennung (Text)",
            "sourceType": "Datenquelle (CSV, OWNTRACKS, GPX, GEOJSON usw.)"
        },
        "exampleCsvTitle": "Beispiel-CSV",
        "formatRulesTitle": "Formatregeln",
        "formatRules": {
            "utf8": "UTF-8-Kodierung erforderlich",
            "header": "Kopfzeile erforderlich (Groß-/Kleinschreibung beachten)",
            "emptyOptional": "Leere optionale Felder: einfach leer lassen (z. B. ,,)",
            "decimalSeparator": "Dezimaltrennzeichen: Punkt (.)",
            "timestampsUtc": "Zeitstempel müssen in UTC sein (mit Z am Ende)"
        },
        "importOptionsTitle": "Importoptionen",
        "dataTypesToImport": "Zu importierende Datentypen:",
        "deselectAll": "Keine auswählen",
        "selectAll": "Alle auswählen",
        "timelineDataLabel": "Zeitleistendaten:",
        "timelineDataNote": "Werden nach dem Import automatisch aus deinen GPS-Daten neu erstellt",
        "importOnlyWithinRange": "Nur Daten im Zeitraum importieren",
        "replaceExistingData": "Vorhandene Daten vor dem Import ersetzen",
        "replaceExistingDataDescription": "Wenn aktiviert, werden vorhandene GPS-Daten im importierten Zeitraum vor dem Import gelöscht. Favoriten sind nicht zeitgebunden: Sind Favoriten im Import enthalten, werden alle vorhandenen Favoriten gelöscht und unabhängig vom Zeitraum durch die Favoriten aus dem Archiv ersetzt. Die Zeitleiste wird anschließend vollständig neu erstellt.",
        "replaceWarningLabel": "Achtung:",
        "replaceWarningText": "Dadurch werden vorhandene Daten dauerhaft gelöscht: GPS-/Zeitleistendaten im Importzeitraum und alle vorhandenen Favoriten, wenn Favoriten enthalten sind. Die Zeitleiste wird vollständig neu erstellt. Lege vorher eine Sicherung an, falls nötig.",
        "startDateLabel": "Startdatum",
        "startDatePlaceholder": "Startdatum wählen",
        "endDateLabel": "Enddatum",
        "endDatePlaceholder": "Enddatum wählen",
        "startImport": "Import starten",
        "demoDisabledNote": "Der Import ist im Demo-Modus deaktiviert. Hochgeladene Daten würden den gemeinsamen Demo-Datensatz verändern.",
        "importDurationNote": "Der Import kann je nach Dateigröße einige Minuten dauern.",
        "uploadingFileTitle": "Datei wird hochgeladen",
        "uploading": "Wird hochgeladen",
        "fileLabel": "Datei:",
        "unknownFile": "Unbekannt",
        "sizeLabel": "Größe:",
        "uploadProgressLabel": "Upload-Fortschritt:",
        "largeFileNote": "Große Dateien brauchen je nach Netzwerkgeschwindigkeit einige Minuten zum Hochladen.",
        "currentJobTitle": "Aktueller Import",
        "dataTypesLabel": "Datentypen:",
        "progressLabel": "Fortschritt:",
        "timelineGenerationTitle": "Erstellung der Zeitleiste",
        "initializingTimeline": "Erstellung der Zeitleiste wird vorbereitet …",
        "viewDetailedProgress": "Detaillierten Fortschritt ansehen",
        "importSummaryTitle": "Zusammenfassung des Imports",
        "summaryGpsPoints": "{count} GPS-Punkte",
        "summaryTimelineItems": "{count} Zeitleisten-Einträge",
        "summaryFavoriteLocations": "{count} Favoriten",
        "summaryLocationSources": "{count} Standortquellen",
        "importHistoryTitle": "Importverlauf",
        "refresh": "Aktualisieren",
        "noImportJobs": "Keine Importe gefunden",
        "formats": {
            "geopulse": {
                "label": "GeoPulse",
                "description": "Aus einer GeoPulse-Datei importieren"
            },
            "owntracks": {
                "label": "OwnTracks",
                "description": "Aus einer OwnTracks-Datei importieren"
            },
            "googleTimeline": {
                "label": "Google Timeline",
                "description": "Aus JSON-Dateien von Google Timeline/Takeout importieren"
            },
            "gpx": {
                "label": "GPX",
                "description": "Aus GPX-Track-/Routendateien oder ZIP-Archiven mit mehreren GPX-Dateien importieren"
            },
            "geojson": {
                "label": "GeoJSON",
                "description": "Aus einer GeoJSON-Datei importieren (Point- oder LineString-Features)"
            },
            "csv": {
                "label": "CSV",
                "description": "Aus einer CSV-Datei importieren"
            },
            "immich": {
                "label": "Immich-Fotos",
                "description": "Aufenthalte dort hinzufügen, wo deine Immich-Fotos aufgenommen wurden"
            }
        },
        "formatInfoMessages": {
            "owntracks": "Der OwnTracks-Import fügt deiner GeoPulse-Zeitleiste GPS-Standortdaten hinzu.",
            "googleTimeline": "Der Google-Timeline-Import fügt GPS-Standortdaten und Aktivitäten aus deinen Google-Takeout-Daten hinzu.",
            "gpx": "Der GPX-Import fügt deiner GeoPulse-Zeitleiste GPS-Tracks und -Routen hinzu. Du kannst eine einzelne GPX-Datei oder ein ZIP-Archiv mit mehreren GPX-Dateien importieren.",
            "geojson": "Der GeoJSON-Import fügt deiner GeoPulse-Zeitleiste GPS-Standortdaten aus Point- und LineString-Features hinzu.",
            "csv": "Der CSV-Import fügt deiner GeoPulse-Zeitleiste GPS-Standortdaten aus einer strukturierten CSV-Datei hinzu. Bereite deine Daten mit der CSV-Vorlage unten vor.",
            "fallback": "Der {label}-Import fügt deiner GeoPulse-Zeitleiste Standortdaten hinzu."
        },
        "uploadPhase": {
            "starting": "Upload wird gestartet …",
            "uploading": "Datei wird auf den Server hochgeladen …",
            "inProgress": "Upload läuft …",
            "finalizing": "Upload wird abgeschlossen …",
            "processing": "Datei wird verarbeitet …"
        },
        "progressPhase": {
            "validating": "Dateiformat wird geprüft …",
            "parsing": "Importdaten werden gelesen …",
            "importingBulk": "GPS-Punkte werden importiert (Masseneinfügung) …",
            "importingMerge": "GPS-Punkte werden importiert (Abgleich mit vorhandenen Daten) …",
            "generatingTimeline": "Zeitleiste wird erstellt …"
        },
        "gpsPointsLoaded": "{loaded} / {total} GPS-Punkte geladen",
        "locationsGeocoded": "{resolved} / {total} Orte geocodiert{pending}",
        "pendingSuffix": " ({count} ausstehend)",
        "demoToast": "Der Import ist im Demo-Modus deaktiviert.",
        "importInProgressSummary": "Import läuft",
        "importStartedSummary": "Import gestartet",
        "importStartedDetail": "Dein Import wurde angelegt und wird verarbeitet",
        "importFailedSummary": "Import fehlgeschlagen",
        "importFailedFallback": "Import konnte nicht gestartet werden",
        "refreshFailedSummary": "Aktualisieren fehlgeschlagen",
        "refreshFailedFallback": "Importe konnten nicht aktualisiert werden",
        "templateDownloadedSummary": "Vorlage heruntergeladen",
        "templateDownloadedDetail": "Die CSV-Vorlage wurde heruntergeladen",
        "templateDownloadFailedSummary": "Download fehlgeschlagen",
        "templateDownloadFailedFallback": "CSV-Vorlage konnte nicht heruntergeladen werden",
        "invalidFileSummary": "Nicht unterstützte Datei",
        "invalidFileDetail": "{name} ist keine {label}-Datei. Unterstützt: {extensions}",
        "importFailedUnknown": "Der Import ist aus unbekanntem Grund fehlgeschlagen.",
        "jobRunningHint": "Du kannst diese Seite verlassen, während der Import läuft. Du bekommst eine Benachrichtigung, sobald er fertig ist.",
        "viewTimeline": "Zeitleiste ansehen",
        "coverageUpdating": "Die Abdeckung wird im Hintergrund aktualisiert.",
        "coverageUpdatingAfterFailure": "Die von diesem Import gespeicherten GPS-Punkte werden im Hintergrund in die Abdeckung übernommen.",
        "coverageOff": "Die Abdeckung ist ausgeschaltet; sie holt diesen Import nach, sobald du sie einschaltest.",
        "openCoverage": "Abdeckung öffnen"
    },
    "immichImport": {
        "intro": "Fügt Aufenthalte dort hinzu, wo deine Immich-Fotos aufgenommen wurden, an Tagen ohne andere GPS-Daten. Fotos, die nah beieinander und kurz nacheinander entstanden sind, werden zu einem Aufenthalt, ein einzelnes Foto zu einem kurzen Aufenthalt. Die Zeit zwischen den Aufenthalten bleibt eine Lücke: Fotos zeigen, wo du warst, nicht wie du dorthin gekommen bist.",
        "notConfigured": "Verbinde Immich in deinem Profil, um Aufenthalte aus deinen Fotos hinzuzufügen.",
        "openImmichSettings": "Immich-Einstellungen öffnen",
        "photosTitle": "Zu verwendende Fotos",
        "albumsLabel": "Alben",
        "albumsPlaceholder": "Alle meine Fotos",
        "albumsHint": "Leer lassen, um alle deine Fotos zu verwenden. Es werden nur deine eigenen Fotos verwendet, keine von Partnern geteilten.",
        "albumsLoadFailed": "Immich-Alben konnten nicht geladen werden",
        "limitToRange": "Nur Fotos aus einem Zeitraum",
        "preview": "Vorschau",
        "previewHint": "Nichts wird gespeichert, bevor du importierst. Das Lesen einer großen Bibliothek kann eine Minute dauern.",
        "previewFailedSummary": "Vorschau fehlgeschlagen",
        "previewTitle": "Vorschau",
        "photosFound": "Gefundene Fotos",
        "photosUsed": "Verwendete Fotos",
        "staysToAdd": "Neue Aufenthalte",
        "daysFilled": "Gefüllte Tage",
        "period": "Vom {first} bis {last}",
        "skippedTitle": "Nicht verwendete Fotos",
        "skipped": {
            "dayHasTracking": "An Tagen, die bereits GPS-Daten haben",
            "noLocation": "Ohne Standort",
            "noTime": "Ohne Aufnahmezeit",
            "notOwned": "Von anderen Immich-Nutzern geteilt",
            "archivedOrHidden": "Archiviert, ausgeblendet oder im Papierkorb",
            "notAnImage": "Videos"
        },
        "nothingToImport": "Keines dieser Fotos kann hinzugefügt werden: Sie haben keinen Standort oder wurden an Tagen aufgenommen, die bereits GPS-Daten haben.",
        "plannedStaysTitle": "Neue Aufenthalte",
        "photoCount": "Fotos: {count}",
        "moreStays": "… und {count} weitere",
        "importButton": "Aufenthalte importieren ({count})",
        "replaceNote": "Ein erneuter Import eines Zeitraums ersetzt die Aufenthalte, die ein früherer Immich-Import dort hinzugefügt hat.",
        "removeTitle": "Foto-Aufenthalte entfernen",
        "removeDescription": "Löscht alle Punkte, die Immich-Importe hinzugefügt haben, und erstellt deine Zeitleiste neu. Deine aufgezeichneten GPS-Daten bleiben unverändert.",
        "removeButton": "Immich-Aufenthalte entfernen",
        "removeConfirmHeader": "Immich-Aufenthalte entfernen?",
        "removeConfirmMessage": "Alle aus Immich-Fotos hinzugefügten Aufenthalte werden entfernt und deine Zeitleiste wird neu erstellt.",
        "removedSummary": "Immich-Aufenthalte entfernt",
        "removedDetail": "{count} Punkte entfernt. Deine Zeitleiste wird neu erstellt.",
        "nothingToRemove": "Es gibt keine Immich-Aufenthalte zum Entfernen.",
        "removeFailedSummary": "Entfernen fehlgeschlagen"
    }
}
