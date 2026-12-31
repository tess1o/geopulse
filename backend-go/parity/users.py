"""Compares registration, sign-in, sessions, API tokens, invitations, profiles, preferences and OIDC."""
from both import Comparison, everywhere

c = Comparison({"Invalid avatar", "Api token invalid", "logout_token is required", "Unknown OIDC provider"},
               lambda a, b: a == "?" or a is None and b == "Authentication is required")  # "?" is the field of a body that is no object
both = c.both


def cookie(name="cookie_gp_session"):
    return {"Cookie": "gp_session={" + name + "}"}


R, S, ME = "/registrations", "/auth/sessions", "/users/me"
person = lambda name, **more: {"email": f"{name}@example.invalid", "password": "password-1", "fullName": name, **more}
both("GET", S + "/current")
both("POST", R, person("anna", timezone="Europe/Kiev", language="uk"))
both("POST", R, person("anna"))
both("POST", R, person("ANNA"))
both("POST", R, person("ben"))
for body in ({}, person("x", email="x"), person("x", email="a..b@c"), person("x", email="a@b"), person("x", password="ab"), person("x", password="x" * 129),
             person("y", fullName=""), person("y", language="xx"), person("y", language=""), person("z", timezone="Nowhere"), person("z2", timezone="+02:00"),
             person("x", email="x" * 250 + "@b.c"), b"[]", b"{", b"null"):
    both("POST", R, body)
login = lambda name, password="password-1": {"email": f"{name}@example.invalid", "password": password}
for body in (login("anna", "wrong"), login("nobody"), {}, {"email": "", "password": ""}, b"{oops"):
    both("POST", S, body)
both("POST", S, login("ANNA"))
both("GET", ME, headers=cookie())
both("GET", ME)
both("GET", ME, headers={"Cookie": "gp_session=gp_bs_unknown"})
both("GET", ME, headers={"Authorization": "Bearer x"})
both("GET", ME, headers={"Authorization": "Basic eDp5", **cookie()})
both("GET", ME, headers={"X-API-Key": "x"})
both("GET", ME, headers={"X-API-Key": "gp_sa_x", "Authorization": "Bearer gp_sa_y"})

for body in ({"fullName": "Anna"}, {}, {"fullName": ""}, {"avatar": "/avatars/avatar20.png"}, {"avatar": "/avatars/avatar21.png"}, {"avatar": "/avatars/../x"}, {"avatar": ""},
             {"timezone": "America/New_York"}, {"timezone": ""}, {"uiPreferences": {"timeFormat": "12h", "dateFormat": "YMD"}}, {"uiPreferences": {"timeFormat": "13h"}},
             {"uiPreferences": {"dateFormat": ""}}, {"uiPreferences": {"language": "DE"}}, {"uiPreferences": {"language": "de"}}, {"uiPreferences": {"distanceUnit": "FEET"}},
             {"uiPreferences": {"defaultRedirectUrl": "/app/x"}}, {"uiPreferences": {"defaultRedirectUrl": "//x"}}, {"uiPreferences": {"defaultRedirectUrl": "https://x"}},
             {"uiPreferences": {"defaultRedirectUrl": ""}}, {"uiPreferences": {"timeDisplayMode": "location", "temperatureUnit": "FAHRENHEIT", "distanceUnit": "MILES"}}, {"uiPreferences": None}):
    both("PATCH", ME, body, cookie())
D = "/preferences/timeline-display"
both("GET", D, headers=cookie())
for body in ({}, {"pathWidth": 5, "colorScheme": "HIGH_CONTRAST"}, {"pathWidth": 1}, {"pathWidth": 11}, {"pathWidth": 2.5}, {"pathMaxPoints": 1001}, {"pathMaxPoints": -1},
             {"pathSimplificationTolerance": 0.5}, {"pathSimplificationTolerance": 100.5}, {"pathSimplificationTolerance": 20}, {"mapRenderMode": "x"}, {"mapRenderMode": "RASTER"},
             {"defaultPathColor": "#12345"}, {"defaultPathColor": "#123456", "activePathColor": "#ABCDEF"}, {"defaultPathColor": ""}, {"customMapTileUrl": "ftp://x/{z}{x}{y}"},
             {"customMapTileUrl": "https://x/{z}/{x}"}, {"customMapTileUrl": "https://x/{z}/{x}/{y}.png"}, {"customMapTileUrl": ""}, {"customMapStyleUrl": "https://x/page"},
             {"customMapStyleUrl": "https://x/a.json"}, {"customMapStyleUrl": "https://x/{z}.json"}, {"defaultDateRangePreset": "lastWeek"}, {"defaultDateRangePreset": "x"},
             {"mapMatchingEnabled": True}, {"mapMatchingEnabled": False}, {"mapMatchingExcludedMovementTypes": ["CAR", "WALK", "CAR"]}, {"mapMatchingExcludedMovementTypes": ["FLIGHT"]},
             {"mapMatchingExcludedMovementTypes": ["x"]}, {"mapMatchingExcludedMovementTypes": []}, {"showMapScale": False, "pathOutlineEnabled": True, "enable3dBuildingsByDefault": True},
             {"speedBandPalette": "OFF", "heatmapGradient": "CIVIDIS", "dayPalette": "TOL_MUTED", "pathColorMode": "DAY"}, {"speedBandPalette": "x"}, {"heatmapGradient": "x"}, {"dayPalette": "x"}):
    both("PUT", D, body, cookie())

csrf = {"Cookie": "gp_session={cookie_gp_session}; csrf-token=a", "X-CSRF-Token": "a"}
png = b"\x89PNG\r\n\x1a\nrest"
both("PUT", ME + "/avatar", form=("image/png", png), headers=cookie())
both("PUT", ME + "/avatar", form=("image/png", png), headers={**csrf, "X-CSRF-Token": "b"})
for form in (("image/png", png), ("image/jpeg", png), ("image/gif", png), ("image/png", b""), ("image/png", png + b"x" * (1 << 20))):
    both("PUT", ME + "/avatar", form=form, headers=csrf)
both("GET", ME, headers=cookie(), save={"user": lambda b: b["userId"]})
both("GET", "/users/{user}/avatar", headers=cookie())
both("GET", "/users/{user}/avatar")
both("GET", "/users/x/avatar", headers=cookie())
both("GET", "/users/00000000-0000-0000-0000-000000000000/avatar", headers=cookie())
both("PATCH", ME, {"avatar": "/avatars/avatar1.png", "fullName": "Anna"}, cookie())
both("GET", "/users/{user}/avatar", headers=cookie())

T = "/api-tokens"
keep = {"token": lambda b: b["token"], "id": lambda b: b["apiToken"]["id"]}
both("POST", T, {"name": "one", "scopes": ["gps:ingest", "READ"]}, cookie(), keep)
for body in ({}, {"scopes": []}, {"scopes": ["all", "read"]}, {"scopes": ["x"]}, {"name": "x" * 121, "scopes": ["all"]}, {"scopes": ["all"], "expiresAt": "2020-01-01T00:00:00Z"},
             {"name": " ", "scopes": ["all"], "expiresAt": "2099-01-01T00:00:00Z"}):
    both("POST", T, body, cookie())
both("GET", T, headers=cookie())
for scope in ("read", "all", "x", ""):
    both("GET", T + "?scope=" + scope, headers=cookie())
key = {"X-API-Key": "{token}"}
both("GET", T + "/current", headers=key)
both("GET", T + "/current", headers=cookie())
both("GET", "/favorites", headers=key)
both("POST", "/favorites/points", {"name": "x"}, key)
both("GET", T, headers={"Authorization": "Bearer {token}"})
both("PUT", ME + "/password", {}, key)
both("GET", T, headers=cookie())
for body in ({"name": "two"}, {"name": ""}, {"name": "x", "expiresAt": "2020-01-01T00:00:00Z"}):
    both("PUT", T + "/{id}", body, cookie())
both("PUT", T + "/x", {"name": "x"}, cookie())
both("PUT", T + "/00000000-0000-0000-0000-000000000000", {"name": "x"}, cookie())
both("DELETE", T + "/{id}", headers=cookie())
both("DELETE", T + "/{id}", headers=cookie())
both("GET", "/favorites", headers=key)
both("GET", T, headers=cookie())

A = "/auth/api-sessions"
tokens = {"access": lambda b: b["accessToken"], "refresh": lambda b: b["refreshToken"]}
both("POST", A, login("anna", "wrong"))
both("POST", A, login("anna"), save=tokens)
both("GET", ME, headers={"Authorization": "Bearer {access}"})
both("POST", A + "/current/refresh", {"refreshToken": "{refresh}"}, save={"access2": tokens["access"], "refresh2": tokens["refresh"]})
both("GET", ME, headers={"Authorization": "Bearer {access}"})
both("GET", ME, headers={"Authorization": "Bearer {access2}"})
both("POST", A + "/current/refresh", {"refreshToken": "{refresh}"})
for body in ({}, {"refreshToken": ""}, {"refreshToken": "x"}):
    both("POST", A + "/current/refresh", body)
both("DELETE", S + "/current", headers={"Authorization": "Bearer {access2}"})
both("GET", ME, headers={"Authorization": "Bearer {access2}"})
both("POST", "/auth/mobile-codes", headers=cookie(), save={"code": lambda b: b["code"]})
both("POST", "/auth/mobile-sessions", {"sessionCode": "{code}"})
both("POST", "/auth/mobile-sessions", {"sessionCode": "{code}"})
for body in ({}, {"sessionCode": "x"}):
    both("POST", "/auth/mobile-sessions", body)
both("POST", "/auth/demo-sessions", {"personaId": "kyiv"})

everywhere("""INSERT INTO user_invitations (token, created_by, expires_at, revoked, created_at) SELECT t, u.id, now() + e::interval, r, now()
    FROM (SELECT id FROM users LIMIT 1) u, (VALUES ('good', '1 day', false), ('late', '-1 day', false), ('revoked', '1 day', true)) v (t, e, r)""")
for token in ("good", "late", "revoked", "unknown"):
    both("GET", "/registration-invitations/" + token)
    both("POST", f"/registration-invitations/{token}/registrations", person("anna"))
    both("POST", f"/registration-invitations/{token}/registrations", {})
    both("POST", f"/registration-invitations/{token}/registrations", person("invited"))
    both("GET", "/registration-invitations/" + token)

P = ME + "/password"
for body in ({}, {"newPassword": "x"}, {"oldPassword": "x", "newPassword": "x"}, {"oldPassword": "password-1", "newPassword": "password-2"}):
    both("PUT", P, body, cookie())
both("POST", S, login("anna"))
both("POST", S, login("anna", "password-2"), cookie())
for body in ({}, {"password": "x"}, {"password": "password-2"}):
    both("POST", ME + "/deletion", body, cookie())
both("GET", ME, headers=cookie())
both("POST", S, login("anna", "password-2"))
both("POST", S, login("ben"))
everywhere("UPDATE users SET is_active = false WHERE email LIKE 'ben%'")
both("GET", ME, headers=cookie())
both("POST", S, login("ben"))
both("DELETE", S + "/current", headers=cookie())
O = "/auth/oidc"
both("GET", O + "/providers")
both("POST", O + "/login-authorizations/unknown")
start = {"state": lambda b: b["state"]}
answer = c.both("POST", O + "/login-authorizations/fake?redirectUri=/app/x", save=start)
for body in ({}, {"code": "x"}, {"code": "x", "state": "x"}, {"code": "x", "state": "{state}"}):
    both("POST", O + "/callbacks", body)
for body in ({}, {"email": "x", "password": "x", "provider": "x", "linkingToken": "x"}, {"email": "a@b.c", "password": "x", "provider": "x", "linkingToken": "x"}):
    both("POST", O + "/account-links/password", body)
for body in ({}, {"verificationProvider": "fake", "newProvider": "x", "linkingToken": "x"}):
    both("POST", O + "/account-links/oidc", body)
for provider in ("fake", "unknown"):
    for token in ("", "x", "eyJhbGciOiJub25lIn0.eyJzaWQiOiIxIn0."):
        both("POST", O + "/backchannel-logouts/" + provider, form={"logout_token": token})
both("GET", O + "/connections")
both("POST", R, person("cleo"))
both("POST", S, login("cleo"))
both("GET", O + "/connections", headers=cookie())
everywhere("INSERT INTO user_oidc_connections (user_id, provider_name, external_user_id, display_name) SELECT id, 'fake', 'x', 'Cleo' FROM users WHERE full_name = 'cleo'")
both("GET", O + "/connections", headers=cookie())
both("POST", O + "/connections/unknown/authorizations", headers=cookie())
both("POST", O + "/connections/fake/authorizations", headers=cookie())
both("DELETE", O + "/connections/unknown", headers=cookie())
everywhere("UPDATE users SET password_hash = NULL WHERE full_name = 'cleo'")
both("DELETE", O + "/connections/fake", headers=cookie())
everywhere("UPDATE users SET password_hash = 'x' WHERE full_name = 'cleo'")
both("DELETE", O + "/connections/fake", headers=cookie())
both("DELETE", O + "/connections/fake", headers=cookie())
everywhere("UPDATE user_sessions SET auth_method = 'OIDC', oidc_provider = 'fake', idp_id_token = 'a.b.c' WHERE auth_method = 'PASSWORD'")
both("DELETE", S + "/current", headers=cookie())
c.finish()
