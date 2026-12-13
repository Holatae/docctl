# 3. Föreslagen arkitektur

## 3.1 Översikt

En binär, `docctl`, med fyra ingångar:

```
docctl <cli-kommando>   befintligt CLI, utökat med format v3 (sign, attest, …)
docctl                  befintlig TUI
docctl ui               lokalt läge: webbserver på 127.0.0.1 + webbläsare
docctl serve            organisationsläge: webbserver + SQLite + blob-lager
```

Alla fyra använder samma kärna för format, signering och verifiering
(`pkg/seal`). Organisationsläget lägger till lagring, konton och ärenden.

```
              ┌──────────── web/ (React, Vite) ──────────┐
              │   inbäddat med go:embed i internal/web   │
              └───────────────────┬──────────────────────┘
                                  │ JSON över HTTP
   main.go (Cobra) ──► internal/web ──► internal/server ──► internal/store (SQLite + blobbar)
        │                  │                  │
        │                  └── lokalt läge ───┤
        ▼                                     ▼
   internal/app  ─────────────────────►  pkg/seal  ◄── pkg/ots
   internal/tui                          internal/keys
```

## 3.2 Paket och ansvar

| Paket | Ansvar | Nytt/befintligt |
|---|---|---|
| `pkg/seal` | Manifest- och attesteringsformat v0–v3, `Signer`, verifiering, verifieringsresultat med tre utfall, säker läsning av ZIP | Befintligt, utökas |
| `pkg/ots` | Läsa, verifiera och uppgradera OpenTimestamps-bevis. Antingen en tunn wrapper kring `github.com/nbd-wtf/opentimestamps` eller en egen minimal implementation med testvektorer (se 05 §6) | Nytt |
| `internal/keys` | Personligt nyckelförråd: generering, upplåsning, export, återkallelse | Befintligt, ändras |
| `internal/app` | Arbetsutrymmet på disk (bygg, försegla mapp, verifiera sökväg) och de operationer som `docctl ui` kör lokalt | Befintligt |
| `internal/store` | SQLite-schema, migreringar, frågor, innehållsadresserat blob-lager | Nytt |
| `internal/server` | Domänlogik för organisationsläget: handlingar, versioner, ärenden, personer, nyckelregister, händelselogg, jobb (OTS-uppgradering) | Nytt |
| `internal/web` | HTTP-routing, autentisering, sessioner, CSRF, JSON, statiska filer (`//go:embed all:dist`). Två konfigurationer: lokal och server | Nytt |
| `web/` | React-applikationen | Nytt |

Principer:

- **Inga gränssnitt "för säkerhets skull".** `internal/server` använder
  `internal/store` direkt. Tester körs mot en riktig SQLite i en temporär
  katalog, vilket är snabbt och realistiskt.
- **Kryptografin finns på ett ställe.** Ingen kod utanför `pkg/seal` och
  `internal/keys` anropar go-crypto direkt. Webblagret får aldrig egen
  verifieringslogik.
- **`pkg/seal` förblir fristående.** Den ska gå att använda för att
  verifiera ett arkiv utan resten av docctl.

## 3.3 Beroenden

| Beroende | Varför | Alternativ som avfärdats |
|---|---|---|
| `net/http` (stdlib) | Routing och server | Gin, Echo: ger inget vi behöver |
| `modernc.org/sqlite` | SQLite utan CGO, statisk binär, enkel korskompilering | `mattn/go-sqlite3` (CGO), PostgreSQL (separat tjänst) |
| `golang.org/x/crypto/argon2` | Lösenordshashning | bcrypt (fungerar, men argon2id är bättre som standard) |
| TOTP | RFC 6238 är ~40 rader med `crypto/hmac`. Antingen egen kod med RFC-testvektorer eller `pquerna/otp` | – |
| `ProtonMail/go-crypto` | Redan i bruk | – |
| OTS-bibliotek | Se 05 §6 | Python-klienten `ots` som körbart program |
| Frontend: React 19, Vite, TypeScript, Astryx | Enligt önskemål | – |

Migreringar av databasschemat görs med numrerade SQL-filer som bäddas in och
körs i en transaktion vid start. Inget migreringsramverk behövs.

## 3.4 Frontend och embed

- `web/` är ett Vite-projekt. `npm run build` skriver till
  `internal/web/dist/`.
- `internal/web/embed.go`: `//go:embed all:dist` och `http.FileServerFS`.
  Okända sökvägar som inte börjar med `/api/` ger `index.html` (SPA).
- En platshållare (`dist/index.html` med texten "gränssnittet är inte byggt")
  checkas in så att `go build ./...` och `go test ./...` fungerar utan Node,
  vilket CLAUDE.md:s krav före commit förutsätter.
- CI och releasebyggen kör `npm ci && npm run build` före `go build`.
  Dockerfilen blir ett flerstegsbygge: Node-steg → Go-steg → en minimal
  image. Testimagen med typst, pandoc och libreoffice är separat.
- Under utveckling: `vite dev` med proxy mot `docctl serve --dev`.
- API-typer: skrivs för hand i `web/src/api/types.ts`, plus ett test i Go
  som serialiserar exempelsvar och jämför dem med en JSON-fixtur som även
  frontendtesterna läser. OpenAPI eller kodgenerering införs först om API:et
  växer så mycket att det behövs.

## 3.5 Lokalt läge (`docctl ui`)

**Samma lagring som servern, med en användare.** Beslut (12, B10): det
lokala läget använder också SQLite och blob-lagret via `internal/store`.
Databas och blobbar ligger i `os.UserDataDir()`-motsvarigheten
(`$XDG_DATA_HOME/docctl`, `~/Library/Application Support/docctl`,
`%AppData%\docctl`). Därmed finns *en* kodväg för handlingar, versioner,
attesteringar och verifiering i båda lägena. Skillnaden ligger i
`internal/web` och i konfigurationen:

| | Lokalt läge | Organisationsläge |
|---|---|---|
| Konton och inloggning | Inga. Engångstoken per start (nedan) | Konton, sessioner, 2FA |
| Roller | Användaren är allt | Administratör, handläggare, läsare |
| Personer och nyckelregister | Bara den egna personen och betrodda publika nycklar | Fullt register |
| Ärenden | Lokala attesteringar med flera signerare (som v2 i dag) | Ärenden med tilldelning |
| Organisationsfunktioner | Dolda | Synliga för behöriga |

Utöver databasen arbetar det lokala läget mot:

- det personliga nyckelförrådet (`os.UserConfigDir()/docctl/keys/`). Privata
  nycklar ligger **inte** i databasen, så att en säkerhetskopia av
  databasen aldrig innehåller dem
- befintliga arbetsutrymmen och arkivmappar, som kan *öppnas* (visas och
  verifieras på plats) eller *importeras* (läggs i blob-lagret som
  handlingar, se 09 §9.5)
- kopplingar till organisationsservrar, med en token per server (se 08)

`docctl ui` är därmed också den lokala signeringsklienten (se 08).

**Säkerhet i den lokala webbservern:**

| Hot | Åtgärd |
|---|---|
| Andra datorer på nätverket | Lyssna bara på `127.0.0.1` (och `::1`), aldrig på `0.0.0.0` |
| Andra lokala användare och processer | Slumpmässig port och en slumpmässig token på 256 bitar per start. Webbläsaren öppnas med `http://127.0.0.1:<port>/#token=…`. Fragmentet skickas inte till servern i Referer eller loggar. Frontenden byter token mot en `HttpOnly`-cookie med `SameSite=Strict`, och tokenen kan bara användas en gång |
| DNS-rebinding | Avvisa varje begäran där `Host` inte är exakt `127.0.0.1:<port>` eller `localhost:<port>` |
| CSRF från andra flikar | Kräv `Origin` lika med den egna adressen på alla begäranden som ändrar något, plus `SameSite=Strict`. Ingen CORS alls |
| XSS som når nyckeloperationer | Strikt CSP (`default-src 'self'`, inga inline-skript), inga externa resurser. Kontrollera att Astryx och StyleX fungerar utan inline-stilar, eller tillåt bara `style-src 'self'` med hash |
| Godtycklig filåtkomst | API:et tar bara sökvägar inom rotmappar som användaren har valt. Sökvägarna normaliseras och kontrolleras mot `..` och symlänkar, med samma regler som `ValidatePath` |
| Upplåst nyckel i minnet | Nyckeln låses upp per signering och nollställs efteråt så långt Go tillåter. Lösenfrasen lagras aldrig |
| Signering utan att användaren vet om det | Varje signering kräver lösenfrasen eller gpg-agentens PIN. Ingen "kom ihåg" i MVP |
| Processen glöms kvar | Servern stängs när sista fliken har varit stängd i N minuter (heartbeat), eller med Ctrl+C |

## 3.6 Organisationsläge (`docctl serve`)

- **Konfiguration:** en datakatalog (`--data /var/lib/docctl`) med
  `docctl.db`, `blobs/` och `config.yaml` (extern URL, valfri SMTP, valfri
  OTS-kalender och källa för blockhuvuden). Första start skapar ett
  administratörskonto via en engångslänk som skrivs till loggen.
- **TLS:** I första hand bakom en omvänd proxy (Caddy, Traefik) som sköter
  TLS. Inbyggd ACME kan övervägas senare. Cookies är alltid `Secure`
  utom med `--dev`.
- **Autentisering:**
  - Lösenord med argon2id, minst 12 tecken, kontroll mot en inbäddad lista
    över vanliga lösenord.
  - Sessioner: slumpmässiga 256-bitars ID:n, bara SHA-256 av dem sparas i
    databasen. Cookien har `HttpOnly`, `Secure` och `SameSite=Lax`, med
    tidsgräns för inaktivitet och absolut livslängd. Sessionen roteras vid
    inloggning och vid ändrad behörighet.
  - CSRF: kontroll av `Origin` plus `SameSite`. Alla API-anrop som ändrar
    något kräver JSON (`Content-Type: application/json`).
  - 2FA: TOTP i MVP, obligatoriskt för administratörer. Engångskoder för
    återställning. Passkeys (WebAuthn) senare.
  - Hastighetsbegränsning per konto och IP vid inloggning.
  - Inbjudan och återställning: en engångstoken (bara hashen sparas) med
    7 dygns giltighet. Länken skickas med SMTP om det är konfigurerat,
    annars visas den för administratören.
  - Avaktivering: kontot spärras och sessionerna avslutas. Personen och
    historiken finns kvar.
  - OIDC förbereds genom en tabell `account_login` (metod, subject). Mer
    görs inte nu.
- **Bakgrundsjobb:** en goroutine med en tabell `jobs` i SQLite (OTS-stämpling,
  OTS-uppgradering, verifiering av nya signaturer). Ingen kö-tjänst.
- **Dimensionering:** Målet är en liten VPS (cirka 2 GB RAM, 20 GB lagring).
  Det räcker med god marginal, eftersom servern är en Go-process utan Node,
  Python eller en separat databastjänst. Förväntad minnesanvändning i vila
  är några tiotal MB. Det som kräver uppmärksamhet:
  - uppladdningar och hashning strömmas och läses aldrig in helt i minnet
  - en konfigurerbar största filstorlek (standard 100 MB) och en
    varning när disken är 80 % full
  - blobbar dedupliceras automatiskt eftersom de är innehållsadresserade
  - SQLite med `WAL` och en enda skrivande anslutning
  - säkerhetskopior ska skrivas till en annan disk eller värd, inte
    samma 20 GB
- **Container:** en distroless- eller scratch-image med binären, `USER` utan
  root och datakatalogen som volym. OTS i Go gör att inga andra program
  behövs.

## 3.7 Gemensam logik för CLI, webb och klient

| Operation | Implementeras i | Används av |
|---|---|---|
| Bygga och tolka manifest och attestering | `pkg/seal` | alla |
| Signera (`Signer`) | `pkg/seal`, `internal/keys` | CLI, lokalt läge, organisationens stämpel-undernyckel |
| Verifiera arkiv eller ZIP | `pkg/seal` | CLI `verify`, webbens Verifiera, servern vid uppladdning av signaturer, lokal klient före signering |
| OTS | `pkg/ots` | alla |
| Exportera arkivpaket | `pkg/seal` (paketering) + `internal/server` (urval) | server, CLI |

Det är viktigt att servern verifierar en uppladdad signatur med **samma**
funktion som en extern mottagare använder. Då betyder serverns "godkänd"
detsamma som mottagarens.
