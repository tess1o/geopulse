import Foundation

/// A country's flag from its name, like the web's `countryFlags.js`: the system's country names in several languages
/// plus the web's aliases ("USA", "Russian Federation", "Côte d'Ivoire"…), as a flag emoji.
public enum CountryFlags {
    /// "🇺🇦" for "Ukraine", "Україна" or "UA"; nil for a name it doesn't know.
    public static func emoji(for country: String?) -> String? {
        code(for: country).map(emoji(code:))
    }

    /// The ISO 3166 code, lowercase.
    public static func code(for country: String?) -> String? {
        guard let country else { return nil }
        let trimmed = country.trimmingCharacters(in: .whitespaces).lowercased()
        if trimmed.count == 2, trimmed.allSatisfy(\.isLetter) {
            if trimmed == "uk" { return "gb" }
            if knownCodes.contains(trimmed) { return trimmed }
        }
        let name = normalized(country)
        return name.isEmpty ? nil : names[name]
    }

    public static func emoji(code: String) -> String {
        code.uppercased().unicodeScalars.compactMap { Unicode.Scalar(127_397 + $0.value) }.map(String.init).joined()
    }

    /// Like the web's `normalizeCountryName`: no accents, "&" as "and", letters and digits only, no leading "the".
    static func normalized(_ value: String) -> String {
        var text = value.folding(options: [.diacriticInsensitive, .caseInsensitive], locale: Locale(identifier: "en_US_POSIX"))
            .replacingOccurrences(of: "&", with: " and ")
        text = String(
            text.unicodeScalars.map { CharacterSet.letters.contains($0) || CharacterSet.decimalDigits.contains($0) ? Character($0) : " " })
        var words = text.split(separator: " ").map(String.init)
        if words.first == "the" { words.removeFirst() }
        return words.joined(separator: " ").lowercased()
    }

    private static let locales = ["en", "fr", "de", "es", "pt", "it", "nl", "pl", "uk", "ru", "tr"]

    private static let knownCodes: Set<String> = Set(Locale.Region.isoRegions.map { $0.identifier.lowercased() }.filter { $0.count == 2 })

    private static let aliases: [String: String] = [
        "bolivia": "bo", "bolivia plurinational state of": "bo", "bolivarian republic of venezuela": "ve", "brunei": "bn",
        "brunei darussalam": "bn", "burma": "mm", "cabo verde": "cv", "cape verde": "cv", "congo brazzaville": "cg",
        "congo kinshasa": "cd", "cote d ivoire": "ci", "czech republic": "cz", "democratic people s republic of korea": "kp",
        "democratic republic of congo": "cd", "democratic republic of the congo": "cd", "dr congo": "cd", "drc": "cd",
        "east timor": "tl", "england": "gb", "eswatini": "sz", "federated states of micronesia": "fm", "great britain": "gb",
        "holy see": "va", "iran": "ir", "iran islamic republic of": "ir", "islamic republic of iran": "ir", "ivory coast": "ci",
        "korea democratic people s republic of": "kp", "korea republic of": "kr", "lao people s democratic republic": "la",
        "laos": "la", "macao": "mo", "macau": "mo", "macedonia": "mk", "micronesia": "fm", "moldova": "md",
        "moldova republic of": "md", "myanmar": "mm", "north korea": "kp", "northern ireland": "gb",
        "plurinational state of bolivia": "bo", "republic of congo": "cg", "republic of cote d ivoire": "ci",
        "republic of korea": "kr", "republic of moldova": "md", "republic of the congo": "cg", "russia": "ru",
        "russian federation": "ru", "scotland": "gb", "south korea": "kr", "swaziland": "sz", "syria": "sy",
        "syrian arab republic": "sy", "taiwan": "tw", "tanzania": "tz", "tanzania united republic of": "tz",
        "timor leste": "tl", "turkiye": "tr", "u k": "gb", "u s": "us", "u s a": "us", "uk": "gb", "united kingdom": "gb",
        "united republic of tanzania": "tz", "united states": "us", "united states of america": "us", "us": "us", "usa": "us",
        "vatican city": "va", "venezuela": "ve", "venezuela bolivarian republic of": "ve", "viet nam": "vn", "vietnam": "vn",
        "wales": "gb"
    ]

    /// Normalized name → code, from the system's names in each language (first one wins), then the aliases.
    private static let names: [String: String] = {
        var map: [String: String] = [:]
        for identifier in locales {
            let locale = Locale(identifier: identifier)
            for code in knownCodes {
                guard let name = locale.localizedString(forRegionCode: code.uppercased()) else { continue }
                let key = normalized(name)
                if !key.isEmpty, map[key] == nil { map[key] = code }
            }
        }
        for (name, code) in aliases { map[normalized(name)] = code }
        return map
    }()
}
