# 10. Teststrategi

## 10.1 Nivåer

| Nivå | Vad | Verktyg |
|---|---|---|
| Enhetstester | Formattolkning, sökvägar, revokationspolicy, resultatmodell, OTS-tolkning, behörighetsregler | `go test` |
| Tester mot riktig SQLite | `internal/store`, `internal/server`: varje tjänst mot en temporär databas | `go test` med `t.TempDir()` |
| HTTP-tester | `internal/web` med `httptest`: autentisering, CSRF, Host- och Origin-kontroll, behörighet per endpoint | `go test` |
| Interoperabilitet | Signera med docctl → verifiera med gpg, och tvärtom. Gpg-signerare med RSA-, Ed25519- och undernycklar | Finns i `pkg/seal/interop_test.go` och byggs ut. Körs i Docker-imagen |
| Golden-arkiv | Incheckade arkiv i v0, v1 och v2, skapade av äldre docctl-versioner, som verifieras i varje testkörning | `pkg/seal/testdata/golden/` |
| Fuzzing | `ParseManifest`, `ParseAttestation`, ZIP-läsning, OTS-tolkning, nyckelläsning | `go test -fuzz` i CI under en kort tid och längre schemalagt |
| Frontend | Komponenttester med tillgänglighetskontroll | Vitest + Testing Library + axe |
| Från början till slut | `docctl serve` och `docctl ui` i en webbläsare: skapa ärende → exportera underlag → signera med CLI → importera → verifiera export | Playwright, ett fåtal flöden |

## 10.2 Kryptografiska testfall

Varje fall testas både i `pkg/seal` och, när det är relevant, via
verifiering med gpg.

**Signatur och nyckel**
- Giltig signatur med primärnyckel och med signeringsundernyckel.
- En undernyckel utan giltig bindningssignatur, eller med en bindning
  som saknar flaggan för signering → underkänd.
- Nyckeln gick ut före signeringen → underkänd. Nyckeln gick ut efter
  signeringen → godkänd.
- Återkallad med `KeyCompromised` → alltid underkänd.
- Återkallad med `NoReason` och utan skäl → hård (ny policy).
- Återkallad med *retired* efter signeringen, med OTS före återkallelsen →
  godkänd. Utan OTS → kan inte fastställas.
- Bakdaterad signatur (skapandetid före en mjuk återkallelse, OTS efter) →
  kan inte fastställas eller underkänd enligt policy.
- Signatur i framtiden → varning.
- SHA-1-signatur → underkänd.
- RSA-1024 → underkänd. RSA-2048 → godkänd.
- `.sig` med två signaturpaket → avvisas.
- Signatur av texttyp (0x01) → varning, som i dag, eller underkänd i v3.

**Manifest och attestering**
- Ändrad, saknad eller extra fil, en NFC- eller NFD-dubblett, en symlänk,
  `..` i en ZIP, `\` i ett namn.
- `manifest-sha256` i attesteringen stämmer inte → underkänd.
- Signatur saknas för en listad signerare → kravet är inte uppfyllt.
- Extra signatur från en nyckel som inte är listad → rapporteras som en fil
  utanför förteckningen.
- En attestering hänvisar till en tidigare attestering som saknas →
  rapporteras.
- CR i manifestet, BOM i manifestet.

**OTS**
- Ett bevis som hör till en annan fil → underkänd.
- Ofullständigt bevis (bara kalender) → väntar.
- Komplett bevis kontrollerat mot ett känt blockhuvud (en testvektor med
  ett fast huvud, utan nätverk) → verifierad.
- Ett uppgraderat bevis ersätter det gamla utan att någon signatur
  påverkas.
- Testvektorer från python-opentimestamps.

**Tillit**
- Medföljande nyckel utan betrott fingeravtryck → identitet kan inte
  fastställas.
- Nyckelbekräftelse från fel organisationsnyckel → underkänd.
- Bekräftelse som upphävts före signeringen → underkänd. Upphävd efter
  signeringen → godkänd.
- Befattningsintyg som inte täcker signeringstiden → befogenhet underkänd.

## 10.3 Verifiering av äldre arkiv

- `testdata/golden/` innehåller minst: v0 skapat av en tidig docctl, v1 med
  och utan OTS, v1 som ZIP, v2 med 3 signerare och v2 med en saknad
  signatur.
- Golden-arkiven skapas **en gång** med den version som skrev formatet och
  genereras aldrig om. Ett test som skulle kräva att de ändras är ett
  bakåtkompatibilitetsfel.
- Förväntat resultat ligger i `expected.json` per arkiv och jämförs med
  resultatmodellen.

## 10.4 Säkerhetstester

- Behörighet: en tabelldriven test som anropar varje endpoint med varje
  roll och med fel ägare, och kontrollerar svaret.
- Lokal server: begäran med fel `Host`, fel `Origin`, utan token, med
  återanvänd token och sökväg utanför rotmappen → avvisas.
- Rate limit, sessionsrotation, utloggning och avaktiverat konto.
- `govulncheck`, `npm audit`, `gosec` (rådgivande) i CI.

## 10.5 CI

Nuvarande krav (`gofmt`, `go vet`, `go build`, `go test`) gäller oförändrat.
Lägg till:
- ett frontendjobb (`npm ci`, lint, typkontroll, Vitest, build)
- ett interop-jobb i Docker-imagen med gpg
- en kort fuzzning per PR och en längre varje natt
- en kontroll att `go build` fungerar med platshållaren för `dist/`, utan
  Node
