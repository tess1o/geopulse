import Foundation

/// What a server offers on its sign-in page (`GET /api/v1/auth/sessions/current`, no session needed).
public struct SignInOptions: Decodable, Equatable, Sendable {
    public var passwordLoginEnabled: Bool
    public var oidcLoginEnabled: Bool
    public var passwordRegistrationEnabled: Bool
    public var oidcRegistrationEnabled: Bool
    /// Password sign-in stays open to administrators while it is off for everyone else.
    public var adminLoginBypassEnabled: Bool
    public var demoModeEnabled: Bool

    public init(
        passwordLoginEnabled: Bool = true, oidcLoginEnabled: Bool = false, passwordRegistrationEnabled: Bool = false,
        oidcRegistrationEnabled: Bool = false, adminLoginBypassEnabled: Bool = false, demoModeEnabled: Bool = false
    ) {
        self.passwordLoginEnabled = passwordLoginEnabled
        self.oidcLoginEnabled = oidcLoginEnabled
        self.passwordRegistrationEnabled = passwordRegistrationEnabled
        self.oidcRegistrationEnabled = oidcRegistrationEnabled
        self.adminLoginBypassEnabled = adminLoginBypassEnabled
        self.demoModeEnabled = demoModeEnabled
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        // Required: the one field every GeoPulse answers with, so another site's JSON isn't taken for sign-in options.
        passwordLoginEnabled = try container.decode(Bool.self, forKey: .passwordLoginEnabled)
        oidcLoginEnabled = try container.decodeIfPresent(Bool.self, forKey: .oidcLoginEnabled) ?? false
        passwordRegistrationEnabled = try container.decodeIfPresent(Bool.self, forKey: .passwordRegistrationEnabled) ?? false
        oidcRegistrationEnabled = try container.decodeIfPresent(Bool.self, forKey: .oidcRegistrationEnabled) ?? false
        adminLoginBypassEnabled = try container.decodeIfPresent(Bool.self, forKey: .adminLoginBypassEnabled) ?? false
        demoModeEnabled = try container.decodeIfPresent(Bool.self, forKey: .demoModeEnabled) ?? false
    }

    private enum CodingKeys: String, CodingKey {
        case passwordLoginEnabled, oidcLoginEnabled, passwordRegistrationEnabled, oidcRegistrationEnabled,
            adminLoginBypassEnabled, demoModeEnabled
    }

    /// The email and password form is shown: for everyone, or (behind a disclosure) for administrators only.
    public var showsPasswordForm: Bool { passwordLoginEnabled || adminLoginBypassEnabled }
    /// Provider buttons are shown on the sign-in page.
    public var showsProviders: Bool { oidcLoginEnabled }
    /// "Create Account" leads somewhere: a form, or the providers (a first provider sign-in creates the account).
    public var allowsRegistration: Bool { passwordRegistrationEnabled || (oidcLoginEnabled && oidcRegistrationEnabled) }
}

/// The registration form, checked like the web's RegisterPage before anything is sent.
public struct RegistrationForm: Equatable, Sendable {
    public enum Field: Hashable, Sendable { case email, fullName, password, confirmPassword }

    public var email = ""
    public var fullName = ""
    public var password = ""
    public var confirmPassword = ""

    public init(email: String = "", fullName: String = "", password: String = "", confirmPassword: String = "") {
        self.email = email
        self.fullName = fullName
        self.password = password
        self.confirmPassword = confirmPassword
    }

    public static let minimumPasswordLength = 6

    /// One message per field that is not right yet; empty when the form can be sent.
    public var problems: [Field: String] {
        var problems: [Field: String] = [:]
        let email = trimmedEmail
        if email.isEmpty {
            problems[.email] = "Enter your email."
        } else if !Self.looksLikeEmail(email) {
            problems[.email] = "That doesn't look like an email address."
        }
        let name = trimmedName
        if name.isEmpty {
            problems[.fullName] = "Enter your name."
        } else if name.count < 2 {
            problems[.fullName] = "The name needs at least 2 characters."
        } else if name.count > 100 {
            problems[.fullName] = "The name can have at most 100 characters."
        }
        if password.isEmpty {
            problems[.password] = "Choose a password."
        } else if password.count < Self.minimumPasswordLength {
            problems[.password] = "The password needs at least \(Self.minimumPasswordLength) characters."
        } else if password.count > 128 {
            problems[.password] = "The password can have at most 128 characters."
        }
        if confirmPassword.isEmpty {
            problems[.confirmPassword] = "Enter the password again."
        } else if confirmPassword != password {
            problems[.confirmPassword] = "The passwords don't match."
        }
        return problems
    }

    public var trimmedEmail: String { email.trimmingCharacters(in: .whitespacesAndNewlines) }
    public var trimmedName: String { fullName.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// The web's check: something@something.something, no spaces.
    static func looksLikeEmail(_ text: String) -> Bool {
        let parts = text.split(separator: "@", omittingEmptySubsequences: false)
        guard parts.count == 2, !parts[0].isEmpty, !text.contains(where: \.isWhitespace) else { return false }
        let domain = parts[1].split(separator: ".", omittingEmptySubsequences: false)
        return domain.count >= 2 && domain.allSatisfy { !$0.isEmpty }
    }
}

/// The languages GeoPulse has (its `SupportedLanguages`): a new account gets the phone's language when GeoPulse has it.
public enum AccountLanguage {
    public static let supported = ["en", "uk", "de", "nl", "zh"]

    /// "uk" for `["uk-UA", "en-US"]`; nil when none of them is supported (the server then picks its default).
    public static func code(preferred: [String]) -> String? {
        for identifier in preferred {
            let code = identifier.split(whereSeparator: { $0 == "-" || $0 == "_" }).first.map { String($0).lowercased() }
            if let code, supported.contains(code) { return code }
        }
        return nil
    }
}

/// Sentences for sign-in and registration failures.
public enum SignInMessages {
    public static func text(for error: Error) -> String {
        guard let error = error as? APIError else { return error.localizedDescription }
        switch error {
        case let .http(status, code, detail):
            switch code {
            case "INVALID_CREDENTIALS": return "Wrong email or password."
            case "PASSWORD_LOGIN_DISABLED": return "Signing in with a password is turned off on this server. Use single sign-on."
            case "PASSWORD_REGISTRATION_DISABLED": return "Creating accounts with a password is turned off on this server."
            case "USER_REGISTRATION_CONFLICT": return "An account with this email already exists. Sign in instead."
            case "OIDC_LOGIN_DISABLED": return "Single sign-on is turned off on this server."
            case "APP_CONNECTION_INVALID": return "This code was already used or has expired. Make a new QR code in GeoPulse."
            case "APP_CONNECTION_DENIED": return "The connection was denied in GeoPulse."
            case "OIDC_PROVIDER_INVALID": return "This sign-in provider isn't available anymore."
            default: break
            }
            if status == 429 || code == "RATE_LIMIT_EXCEEDED" { return "Too many attempts. Wait a minute and try again." }
            if let detail, !detail.isEmpty { return detail }
            if status == 404 { return "This address doesn't answer like a GeoPulse server. Check it, including any path prefix." }
            return error.localizedDescription
        case .invalidResponse:
            return "This address doesn't answer like a GeoPulse server. Check it, including any path prefix."
        default:
            return error.localizedDescription
        }
    }
}
