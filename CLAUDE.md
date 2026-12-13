# DocCtl — Kodbase-dokumentation

## Vad projektet är

Go-baserat CLI/TUI-verktyg för att hantera föreningsdokument enligt "Document as Code"-principen. Målgrupp: svenska ideella föreningar. Språk i UI och felmeddelanden: svenska.

## Arbetsregler (måste följas)

### Git-flöde

- **`dev` är integrationsbranchen och ska alltid vara den nyaste.** Allt nytt arbete utgår från `origin/dev` och mergas tillbaka till `dev` via PR.
- `main` uppdateras bara från `dev` vid release. `fix/clean-up` och andra gamla brancher är historiska, så bygg inte vidare på dem.
- **Committa aldrig direkt på `dev` eller `main`.** Skapa alltid en ny branch innan du ändrar något:
  ```bash
  git fetch origin
  git checkout -b <typ>/<issue-nr>-<kort-beskrivning> origin/dev
  ```
  Prefix: `feature/` (ny funktion), `fix/` (buggfix), `docs/` (dokumentation), `refactor/`, `test/`, `chore/`.
  Exempel: `feature/42-odt-export`, `fix/57-seal-crash-utan-nyckel`.
- En branch = ett ärende. Blanda inte orelaterade ändringar.
- Skriv om aldrig historik på delade brancher (ingen `push --force` mot `dev`/`main`).

### GitHub Issues

- **Varje ändring ska kopplas till ett GitHub-issue.** Finns det inget issue skapar du ett först:
  ```bash
  gh issue list                       # kolla om det redan finns
  gh issue create --title "..." --body "..." --label bug|enhancement|documentation
  ```
- Upptäcker du buggar eller förbättringar som ligger utanför uppgiften? Skapa ett nytt issue för dem i stället för att fixa dem i samma branch.
- Referera issuet i commits (`Fix seal crash when key is missing (#57)`) och i PR-beskrivningen (`Closes #57`).

### Pull requests

- PR:er riktas mot **`dev`**:
  ```bash
  gh pr create --base dev --title "..." --body "Closes #<nr> ..."
  ```
- Merga inte PR:er och pusha inte till `dev`/`main` utan att användaren uttryckligen har bett om det.

### Innan commit

Alla dessa ska gå igenom:

```bash
gofmt -l .        # ska inte lista några filer
go vet ./...
go build ./...
go test ./...
```

- Commit-meddelanden skrivs på engelska i imperativ form ("Add …", "Fix …"), en rad med max ~72 tecken plus en valfri brödtext.
- Ny logik i `internal/app` och `internal/keys` ska ha tester.

## Build & test

```bash
go build ./...          # Kompilera
go test ./...           # Kör alla tester
go run main.go          # Kör utan att bygga binär
docker build -t docctl-test . && docker run --rm docctl-test   # Tester i Fedora-container med typst/pandoc/libreoffice
```

`pkg/seal/testdata/golden/` innehåller incheckade förseglade arkiv i varje formatversion (0, 1, 2, ZIP och signerat med GnuPG) med förväntat resultat i `cases.json` (`golden_test.go`). De får aldrig ändras för att få ett test att gå igenom: ett ändrat resultat betyder att verifieringen av befintliga arkiv har ändrats. Nya fall skapas med `go test ./pkg/seal -run TestGolden -update-golden`, som inte skriver över befintliga arkiv. `.gitattributes` hindrar git från att ändra radslut i dem.

Externa beroenden som krävs för full funktionalitet: `typst`, `pandoc`, `git`. Valfria: `libreoffice` (FODT-källor; tester hoppas över om det saknas, men Docker-imagen har det) och `ots` (OpenTimestamps). Signering sker i Go via ProtonMail/go-crypto och kräver alltså inte `gpg`.

## Paketarkitektur

| Paket | Ansvar |
|---|---|
| `main.go` | Cobra-kommandon (`init`, `build <källor>`, `seal <källor>` / `seal --dir <mapp>`, `verify <arkiv|zip>`, `key import|list|export|protect|migrate|dir`, `org add`, `update-templates`), startar TUI utan argument. Kommandona använder `RunE` och fel skrivs till stderr |
| `internal/app` | Kärnlogik: build-pipeline, försegling, konfiguration, nyckelkontrakt, hjälpfunktioner |
| `internal/tui` | Terminal UI — Bubble Tea state machine + Huh-formulär |
| `internal/keys` | EdDSA-nyckelgenerering, listning och upplåsning (ProtonMail/go-crypto). Nya nycklar skyddas med Argon2 och AEAD och en lösenfras på minst 12 tecken (`protect.go`: `HasWeakProtection`, `Reprotect`). `public.go`: lokal katalog för andras publika nycklar (`ImportPublicKey`, `ListSignerKeys`, `FindSignerKey`) |
| `internal/assets` | Inbäddade Typst-mallar och `blank.fodt` via `embed.FS` |
| `pkg/seal` | Publikt, fristående förseglings-API (`Seal`, `Verify`, `ParseManifest`, `Signer`, `NewEntitySigner`, `NewGPGSigner`). Flera signerare: `Prepare`, `Sign`, `ReadStatus`, `Package` i `multi.go`. Skriver aldrig till stdout |

## Viktiga datastrukturer

- `Config`, `Association`, `Settings` — `internal/app/config.go`
- `KeyMeta` — `internal/keys/keys.go`
- `mainModel` (Bubble Tea-modell) + `appState` (iota-konstanter) — `internal/tui/tui.go`
- `DocumentType` + konstanter (`DocumentTypeProtokoll`, `DocumentTypeStyrdokument`, `DocumentTypeOther`) — `internal/tui/types.go`

## TUI state machine

`mainModel.Update()` i `tui.go` delegerar till en `updateXxx`-funktion per state. Alla states listas som `appState`-konstanter (iota) längst upp i `tui.go`. Formulär skapas i `forms.go` och återanvänds via `mainModel.activeForm`.

Fel i TUI-flödet sätts i `mainModel.errMsg` och returnerar `tea.Quit`. `StartTUI()` kontrollerar `errMsg` på den returnerade modellen och returnerar det som ett Go-fel. Byggfel får inte sväljas tyst, utan ska visas för användaren.

## Dokumentpipeline

Implementeras i `internal/app/build.go` (`DoBuild`). Källan är antingen Markdown eller FODT, och det får bara finnas **en** `.md`- eller `.fodt`-fil i `källor/` (`findSourceFile` returnerar fel annars). `arkiv/` töms före varje bygge så att inaktuella filer aldrig förseglas; ett förseglat arkiv byggs bara om med `--force`.

**Markdown:**
```
Markdown (YAML-frontmatter)
    ↓  pandoc --template pandoc_klister.typ --citeproc
Typst-kod (*_temp.typ, städas bort efteråt)
    ↓  typst compile
PDF/A-2B   →  arkiv/{namn}.pdf
pandoc     →  arkiv/{namn}.html
pandoc     →  arkiv/{namn}.docx
```

**FODT (Flat OpenDocument):**
```
FODT
    ↓  libreoffice --headless --convert-to pdf (PDF/A-2)
PDF        →  arkiv/{namn}.pdf   (inte bitvis deterministisk, till skillnad från Typst)
    ↓  libreoffice --convert-to odt (temporärt mellansteg, städas bort)
    ↓  pandoc
HTML       →  arkiv/{namn}.html
källa      →  arkiv/{namn}.fodt  (kopia av källfilen)
```
Ingen DOCX skapas för FODT. Nya FODT-dokument skapas från `blank.fodt` eller från användarmallar i `.tooling/mallar/fodt/` (`CreateFODTDocument`, `ListFODTTemplates` i `helpers.go`). Alla funktioner som skapar källfiler (`CreateProtokoll`, `CreateGuidanceDocuments`, `CreateOtherGoverningDocuments`, `CreateFODTDocument`) skriver aldrig över en befintlig fil utan returnerar `ErrDocumentExists`.

**Citeringar:** `.bib`-filer i `källor/` detekteras automatiskt, med fallback till `.tooling/references.bib`. En `.csl`-fil i `källor/` används annars `.tooling/mallar/*.csl` (`findBibArgs`/`findCSLArgs`).

Bilagor i `källor/bilagor/` kopieras till `arkiv/bilagor/` före kompileringen, så att typst/pandoc hittar dem via relativa sökvägar. Systemfiler (`.DS_Store`, `Thumbs.db`, `desktop.ini`) exkluderas från seal och ZIP.

## Förseglingskedja

Själva förseglingen implementeras i `pkg/seal` (`Seal`). `internal/app/seal.go` (`DoSeal`, `DoSealDir`) räknar ut arkivmappen och ZIP-sökvägen, läser `config.yaml` och låter `SealOptions.ZIP`/`OTS` (CLI-flaggorna `--zip`/`--ots`) gå före konfigurationen. Modulsökvägen är `github.com/Holatae/docctl` så att `pkg/seal` kan importeras av andra.

1. Samlar in alla filer i arkivmappen (`collectFiles`). Bara förseglingsfilerna i roten, systemfiler och det som `Options.Exclude` anger utesluts. Oläsbara filer/mappar, symlänkar och filnamn som inte kan skrivas i manifestet (radbrytning, `\`, krock efter NFC-normalisering) avbryter förseglingen, så att inget utelämnas tyst
2. Exporterar den publika nyckeln och SHA-256-hashar den och alla filer
3. Bygger `ATTESTATION.md` och signerar det via `Signer` (go-crypto eller gpg) → `ATTESTATION.md.sig`. Manifestet har ett metadatablock (` ```docctl-manifest `, med `format-version`, `sealed-at` i RFC 3339 med tidszon, `signer-fingerprint`, `generator` och föreningsuppgifter) och en filförteckning i `sha256sum`-format (` ```sha256sums `, sökvägar med `/` i NFC). Formatet specificeras i `docs/manifest-format.md`; ändras det måste specen och `FormatVersion` uppdateras och `ParseManifest` (`pkg/seal/manifest.go`) hållas i synk
4. Ersätter `PUBLIC_KEY.asc`, `ATTESTATION.md` och `.sig` atomiskt (temporära filer + rename, signaturen sist) och tar bort en gammal `ATTESTATION.md.sig.ots`
5. Valfritt: `ots stamp ATTESTATION.md.sig` → `ATTESTATION.md.sig.ots`
6. Valfritt: ZIP-arkiv (`{namn}_Arkivpaket.zip`) om `settings.create_zip: true` eller `--zip`. Skapas efter OTS så att `.ots` kommer med. Misslyckas ZIP returneras ett fel (förseglingen är då redan klar)

**Flera signerare (formatversion 2, `pkg/seal/multi.go`):** `Prepare` skriver manifestet med ett ` ```docctl-signers `-block (`<FP>  <roll>  <namn>`) och `prepared-at`, och lägger signerarnas publika nycklar i `keys/<FP>.asc` (ingår i hasharna). Varje person kör sedan `Sign`, som först kontrollerar att arkivets filer stämmer med manifestet och sedan skriver `signatures/<FP>.sig` (och eventuellt `.sig.ots`). `signatures/` står utanför manifestet. `Verify` godkänner arkivet bara när alla i listan har giltiga signaturer, och ZIP skapas när den sista har signerat. `Seal` (version 1) vägrar skriva över ett förberett arkiv utan `Force`.

Konfigurationen läses en gång. Utanför ett arbetsutrymme (ingen `.tooling` uppåt) används `DefaultConfig()` i minnet. `LoadConfig` skriver aldrig till disk; `config.yaml` skapas av `FirstTimeRun`/`SaveConfig`.

Nyckelkontrakt (PDF som binder en nyckel till en person/förening) genereras i `internal/app/keycontract.go` (`GenerateKeyContract`) från `modul_nyckelkontrakt.typ`.

## Verifiering

`pkg/seal/verify.go` (`Verify`, `VerifyDir`, `VerifyZIP`) läser arkivet via `io/fs`, så ZIP-filer verifieras utan uppackning. Resultatet är en `Report` med en kontroll per aspekt (`Checks`, `pkg/seal/result.go`): integritet, signatur, nyckel, identitet, krav (version 2) och tidsbevis, var och en *godkänd*, *underkänd* eller *kan inte fastställas* med motivering. `Report.Outcome()` sammanfattar. Fel registreras med `r.fail(CheckX, …)` eller `r.missing(…)` så att de knyts till en kontroll. `Report.OK()` finns kvar med samma betydelse som tidigare (sann även utan betrodd signerare) och styr exit-koden; `verify --strict` kräver `Outcome() == OutcomePassed`. `Warnings` påverkar inte resultatet. Viktiga regler:
- Signaturen verifieras med `packet.Config.Time` satt till signaturens skapandetid, så nyckelns utgång/återkallelse bedöms vid signeringen. All signaturkontroll går via `checkDetached` (`pkg/seal/policy.go`), som lägger till det go-crypto v1 inte kontrollerar: exakt ett signaturpaket, inga svaga hashar eller nycklar (SHA-1, DSA, RSA < 2048) och hårda återkallelser enligt RFC 9580 (allt utom superseded/retired underkänner alla signaturer). En mjuk återkallelse efter signeringen ger en varning.
- Utan `TrustedFingerprints`/`Keyring` kontrolleras signaturen mot arkivets egen `PUBLIC_KEY.asc` och rapporten varnar för att signeraren inte är betrodd.
- Bara `ATTESTATION.md`, `.sig` och `.ots` i roten samt systemfiler står utanför manifestet; allt annat som saknas i manifestet rapporteras.
- Manifest i det äldre formatet (version 0) kan fortfarande verifieras.

`internal/app/verify.go` (`DoVerify`) hittar arkivet utifrån arkiv-, källor- eller mötesmappen, skriver rapporten och returnerar `ErrVerificationFailed` så att CLI:t får exit-kod 1.

## Filplatser

| Fil/mapp | Syfte |
|---|---|
| `.tooling/config.yaml` | Föreningar och inställningar, skapas vid `init` |
| `docs/manifest-format.md` | Specifikation av manifestformatet (`ATTESTATION.md`) för externa implementationer |
| `.gitignore`, `.gitattributes` | Skapas/kompletteras vid `init` (befintliga rader behålls). `.gitattributes` sätter `**/arkiv/** -text` så att git inte ändrar radslut i förseglade filer |
| `.tooling/mallar/` | Typst-mallar, kopieras från inbäddad `embed.FS` vid `init` |
| `.tooling/mallar/fodt/` | Användarens egna FODT-mallar |
| `.tooling/references.bib` | Global bibliografi (valfri) |
| `<nyckelförråd>/{OrgID}_{FP}.asc` | Krypterade privata nycklar. Nyckelförrådet ligger utanför arbetsytan: `keys.DefaultDir()` = `$DOCCTL_KEYS_DIR` eller `os.UserConfigDir()/docctl/keys`. Funktionerna i `internal/keys` tar förrådet som argument, inte arbetsytan |
| `<nyckelförråd>/publika/{OrgID}_{FULLT_FP}.asc` | Andras importerade publika nycklar (för signering med flera personer). Privata nycklar avvisas vid import |
| `.keys/` | Nyckelförrådets gamla plats i arbetsytan. Står kvar i `.gitignore`; `docctl key migrate` (`keys.MigrateLegacy`) flyttar innehållet |
| `{OrgID}/mallar/{OrgID}.typ` | Organisationsspecifik Typst-mall, skapas vid `org add` |
| `**/källor/` | Källfiler (Markdown/FODT, bilagor, .bib/.csl) |
| `**/arkiv/` | Byggda och förseglade filer |

## Inbäddade mallar

Lagras i `internal/assets/embeds/` och bäddas in i binären via `//go:embed`. Kopieras till `.tooling/mallar/` vid `init` och kan återställas med `docctl update-templates`. Ändras en mall här måste användare köra `update-templates` för att få ändringen.

| Mall | Funktion |
|---|---|
| `pandoc_klister.typ` | Brygga Pandoc→Typst, mappar YAML-frontmatter till Typst-variabler |
| `router.typ` | Väljer layout-modul utifrån `typ`: `protokoll`, `styrdokument`, annars generisk |
| `karna.typ` | Bassidemall (A4, marginaler, sidfot med org-info, typsnitt) |
| `modul_protokoll.typ` | Layout för protokoll (§-numrering, underskriftssida) |
| `modul_styrdokument.typ` | Layout för styrdokument (versionstabell, 1.1-numrering) |
| `modul_generisk.typ` | Ren layout utan formkrav (avtal, motioner m.m.) |
| `modul_nyckelkontrakt.typ` | Layout för nyckelkontrakt |
| `org_mall_template.typ` | Mall för org-specifik fil, placeholders: `{{ORG_NAMN}}`, `{{ORG_NUMMER}}` |
| `blank.fodt` | Tom FODT-källfil |

## Säkerhet

- Privata nycklar (nyckelförrådet och gamla `.keys/`), lösenfraser och genererade testarbetsytor får aldrig committas.
- Ändringar i `pkg/seal`, `internal/app/seal.go`, `keys.go` eller `keycontract.go` påverkar arkivens juridiska beviskraft. Var försiktig, lägg till tester och nämn det i PR:en.
