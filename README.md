# DocCtl – Föreningsarkiv som Kod

DocCtl är ett plattformsoberoende verksamhetssystem för ideella föreningar som
applicerar "Document as Code" på formell föreningsstyrning. Syftet är att
säkerställa arkivbeständighet och juridisk försegling utan dyra licenskostnader.

**🤖 Transparens angående kodbasen:** För att nå denna MVP har artificiell
intelligens använts för att generera majoriteten av koden. Kärnfokus har legat
på att bevisa konceptet, kryptografin och arkitekturen. Koden fungerar, men
refaktoriseringsbehov finns absolut!

---

## 💡 Varför DocCtl?

Ideell sektor blöder pengar på prenumerationstjänster för e-signering, och
historiska beslut går förlorade i trasiga Word-dokument och raderade
molnmappar. DocCtl löser detta genom att:

* Tvinga fram en "Single Source of Truth" i rena textfiler (Markdown), med
  FODT (LibreOffice) som alternativ för dokument som kräver fri layout.
* Generera deterministiska PDF/A-2B för långtidsarkivering (via Typst).
  FODT-dokument exporteras till PDF/A via LibreOffice, vilket inte är
  bitvis deterministiskt.
* Generera HTML och DOCX för tillgänglighet.
* Ersätta dyra e-signaturer med en decentraliserad, matematisk beviskedja.

---

## 🪆 Säkerhetsmodell: "The Russian Doll"

Dokument förseglas i fyra lager vilket gör manipulation i efterhand praktiskt
omöjlig:

1. **Integritet** — SHA-256-hashning av alla filer i `arkiv/`.
2. **Manifest** — `ATTESTATION.md` binder samman filerna och deras hashar.
3. **Signatur** — `ATTESTATION.md.sig` (EdDSA/GPG) + `PUBLIC_KEY.asc` för verifiering.
4. **Tidsbevis** — `ATTESTATION.md.sig.ots` via OpenTimestamps mot Bitcoins blockkedja *(valfritt)*.

---

## 🔧 Krav

### Obligatoriska
- `go` (1.21+)
- `git`
- `typst`
- `pandoc`

### Valfria
- `libreoffice` — Krävs för att bygga dokument med FODT som källformat
- `opentimestamps-client` (`ots`) — För blockkedjetidsstämpling

---

## 🚀 Kom igång

### 1. Initiera workspace

```bash
./docctl init
```

Skapar `.tooling/` med mallar och `config.yaml`, kompletterar `.gitignore` och
`.gitattributes` (befintliga rader behålls) och kör `git init` om mappen inte
redan är ett git-repo.

### 2. Starta det interaktiva gränssnittet

```bash
./docctl
```

Vid första körningen guidar systemet dig igenom uppstarten automatiskt.

### Huvudmeny (TUI)

| Val | Funktion |
|---|---|
| ✨ Skapa dokument / möte | Skapa nytt protokoll, styrdokument eller annan grundakt |
| 🏗️ Bygg dokument | Kompilera Markdown → PDF, HTML, DOCX |
| 🔒 Försegla arkiv | Signera och försegla ett byggt dokument |
| ⚙️ Inställningar | Hantera föreningar, nycklar och inställningar |
| ❌ Avsluta | Stäng programmet |

### Typiskt arbetsflöde

```
Skapa (Init) → Redigera Markdown → Bygg (Build) → Försegla (Seal)
```

### Konfigurationsfil

Systemets konfiguration lagras i `.tooling/config.yaml`:

```yaml
foreningar:
  MIFF:
    namn: "Minsta Möjliga Förening"
    org_nummer: "802500-0001"
    organ:
      - styrelsen
      - årsmöte
settings:
  create_zip: true           # Skapa ZIP-arkiv (AIP) vid försegling
  use_open_time_stamps: false # Använd blockkedjetidsstämpling
```

---

## 💻 CLI-kommandon

```bash
# Starta interaktivt gränssnitt
./docctl

# Initiera nytt workspace i nuvarande mapp
./docctl init

# Bygg dokument (Markdown → PDF/HTML/DOCX, FODT → PDF/HTML)
./docctl build [sökväg-till-källor]
# Flaggor:
#   -f, --force   Tvinga ombyggnad även om arkivet är förseglat

# Försegla ett byggt dokument
./docctl seal [sökväg-till-källor]
# Försegla en godtycklig mapp, t.ex. ett projekt som inte skapats med docctl
./docctl seal --dir <mapp> --gpg-key <fingeravtryck> --zip
# Flaggor:
#   -k, --key-file  Sökväg till krypterad docctl-nyckelfil (.asc)
#   --gpg-key       Signera med en nyckel i gpg i stället (fingeravtryck).
#                   Fungerar med befintliga nycklar, smartkort och YubiKey.
#   --pin-file      Fil med lösenfrasen (för skript, använd chmod 600)
#   --dir           Försegla en godtycklig mapp i stället för arkiv/
#   --zip, --ots    Skapa ZIP-paket / OpenTimestamps-stämpel. Går före
#                   config.yaml, t.ex. --zip=false
#   -f, --force     Tvinga omförsegling
# Lösenfrasen frågas efter interaktivt. I skript kan den i stället läsas från
# --pin-file eller miljövariabeln DOCCTL_PIN. Den gamla flaggan -p/--pin
# fungerar fortfarande men är osäker: lösenfrasen hamnar i skalhistoriken och
# syns för andra användare i processlistan.

# Verifiera ett förseglat arkiv (mapp eller ZIP)
./docctl verify <arkiv-mapp|zip> --fingerprint <fingeravtryck>
# Flaggor:
#   --fingerprint   Betrott fullständigt fingeravtryck (kan upprepas)
#   --keyring       Fil med betrodda publika nycklar
#   --no-ots        Hoppa över kontrollen av OpenTimestamps-stämpeln
#   --no-zip-limits Stäng av säkerhetsgränserna för ZIP-arkiv (högst 10 000
#                   filer, 8 GiB okomprimerat och 200 gångers komprimering)
#   --strict        Exit-kod 1 om resultatet inte är godkänt, även när det
#                   bara inte kan fastställas (t.ex. utan betrodd nyckel)
# Varje kontroll ger godkänd, underkänd eller kan inte fastställas.

# Skapa en ny förening
./docctl org add [id] [namn] [organisationsnummer]

# Återställ standardmallar till inbyggd version
./docctl update-templates
```

---

## 📄 Dokumenttyper

Dokument skrivs i **Markdown med YAML-frontmatter** eller som **FODT**
(Flat OpenDocument, redigeras i LibreOffice) och lagras under `källor/`.
Varje `källor/`-mapp får bara innehålla **en** källfil (`.md` eller `.fodt`).
Bilagor läggs i `källor/bilagor/`.

`arkiv/` töms och byggs om från grunden vid varje bygge, så lägg aldrig egna
filer där. Ett förseglat arkiv kan bara byggas om med `--force`.

| Källformat | Resultat i `arkiv/` |
|---|---|
| Markdown | `{namn}.pdf` (PDF/A-2B via Typst), `{namn}.html`, `{namn}.docx` |
| FODT | `{namn}.pdf` (PDF/A-2 via LibreOffice), `{namn}.html`, `{namn}.fodt` |

Nya FODT-dokument skapas från en tom mall eller från egna mallar i
`.tooling/mallar/fodt/`. Befintliga källfiler skrivs aldrig över.

### Protokoll

Lagras i: `{OrgID}/Årsakter/{år}/{organ}/{datum}/källor/protokoll.md`

```markdown
---
typ: protokoll
title: Protokoll styrelsen
datum: 2025-05-05
tid: 18:00
plats: Föreningslokalen
ordforande: Namn Namnsson
sekreterare: Namn Namnsson
justerare:
  - Justerare 1
  - Justerare 2
---

## Mötets öppnande
```

### Styrdokument / Policy

Lagras i: `{OrgID}/Grundakter/Styrdokument/{kategori}/{namn}/källor/document.md`

```markdown
---
typ: policy
title: Kommunikationspolicy
version: 1.0
antagen: 2025-01-15 av Styrelsen
---

## 1. Syfte
```

### Andra grundakter

Lagras i: `{OrgID}/Grundakter/{kategori}/{namn}/källor/document.md`

Används för t.ex. avtal, motioner och propositioner. Samma frontmatter-format som styrdokument.

---

## 🗂️ Katalogstruktur

> *Notering: Kortnamnet som ID (t.ex. `MIFF`) kräver att varje förening har en unik förkortning. UUID som organisationsidentifierare är en planerad framtida förbättring.*

```
{workspace}/
├── .tooling/
│   ├── config.yaml              # Föreningar och inställningar
│   └── mallar/                  # Typst-mallar (återställs med update-templates)
│       ├── karna.typ
│       ├── router.typ
│       ├── pandoc_klister.typ
│       ├── modul_protokoll.typ
│       └── modul_styrdokument.typ
│
├── {OrgID}/
│   ├── mallar/
│   │   └── {OrgID}.typ          # Organisationsspecifik mall (anpassningsbar)
│   │
│   ├── Årsakter/
│   │   └── {år}/
│   │       └── {organ}/
│   │           └── {datum}/
│   │               ├── källor/
│   │               │   ├── protokoll.md
│   │               │   └── bilagor/     # Valfria bilagor
│   │               └── arkiv/           # Byggt och förseglat
│   │                   ├── protokoll.pdf
│   │                   ├── protokoll.html
│   │                   ├── protokoll.docx
│   │                   ├── ATTESTATION.md
│   │                   ├── ATTESTATION.md.sig
│   │                   ├── PUBLIC_KEY.asc
│   │                   └── {datum}_Arkivpaket.zip  # Om create_zip: true
│   │
│   └── Grundakter/
│       ├── Styrdokument/
│       │   └── {kategori}/
│       │       └── {namn}/
│       │           ├── källor/
│       │           └── arkiv/
│       └── {kategori}/          # Egna kategorier (Avtal, Motioner, osv.)
│           └── {namn}/
│               ├── källor/
│               └── arkiv/
```

---

## 🔑 Nyckelhantering

Signeringsnycklar genereras och hanteras via TUI:

**Inställningar → Nyckelhantering → Skapa ny signeringsnyckel**

- Nycklar är Ed25519-nycklar krypterade med en lösenfras på minst 12 tecken,
  med Argon2 och AEAD (RFC 9580). GnuPG före version 2.5 kan inte läsa
  sådana nyckelfiler direkt
- Nycklar från äldre versioner skyddas av en PIN-kod och ett svagare skydd.
  `docctl key protect <fingeravtryck>` krypterar om dem med en ny lösenfras.
  Fingeravtrycket ändras inte
- Lagras som ASCII-armored PGP-filer i nyckelförrådet **utanför arbetsytan**,
  så att de inte följer med när arbetsytan synkas med en molntjänst, kopieras
  eller läggs i git. Förrådet ligger i `~/.config/docctl/keys` på Linux,
  `~/Library/Application Support/docctl/keys` på macOS och
  `%AppData%\docctl\keys` på Windows. `docctl key dir` visar var, och
  miljövariabeln `DOCCTL_KEYS_DIR` anger en annan plats, t.ex. ett krypterat
  USB-minne
- Äldre versioner sparade nycklarna i arbetsytans `.keys/`. `docctl key migrate`
  flyttar dem (TUI:t frågar vid start). Filer som redan finns i förrådet skrivs
  aldrig över
- Publika nyckeln exporteras automatiskt som `PUBLIC_KEY.asc` vid försegling

### Andras publika nycklar

För att flera personer ska kunna signera samma dokument behöver den som
förbereder signeringen de andras publika nycklar. De sparas i
nyckelförrådets `publika/`.

```bash
# Hos den som ska signera: exportera den publika nyckeln och skicka filen
docctl key export "B45B 6781 8018 218A C5A6 89EA A15B E32D EB2C 51A0" -o anna.asc

# Hos den som förbereder signeringen: importera och kontrollera
docctl key import anna.asc --org MIFF
docctl key list --org MIFF
```

Jämför alltid fingeravtrycket med personens nyckelkontrakt innan nyckeln
används. Filer med privata nycklar, flera nycklar eller nycklar som har gått ut
eller är återkallade avvisas.

---

## 🗄️ Förseglade arkiv i git

Manifestet hashar varje fil i `arkiv/`, så **alla** filer där måste
versionshanteras för att arkivet ska gå att verifiera efter en klon. Därför
ignorerar `docctl init` inte längre `arkiv/*.pdf` eller `arkiv/*.docx`. Är
filerna stora kan du använda Git LFS.

`init` skapar också en `.gitattributes` med `**/arkiv/** -text`. Den hindrar
git från att konvertera radslut (t.ex. med `core.autocrlf=true` på Windows),
vilket annars skulle ändra `ATTESTATION.md` och göra signaturen ogiltig. Har du
ett äldre arbetsutrymme, kör `docctl init` igen eller lägg till raden själv.

### Verifiera ett arkiv med docctl

```bash
docctl verify MIFF/Årsakter/2025/styrelsen/2025-05-05/arkiv \
  --fingerprint "B45B 6781 8018 218A C5A6  89EA A15B E32D EB2C 51A0"
docctl verify 2025-05-05_Arkivpaket.zip --keyring foreningens-nycklar.asc
```

`verify` kontrollerar signaturen, varje fils SHA-256 och att inga filer
saknas eller har lagts till. Nyckelns giltighet bedöms vid
signeringstillfället, så ett arkiv blir inte ogiltigt för att nyckeln har gått
ut senare, men en nyckel som har återkallats som röjd underkänner alltid
arkivet. Finns `ATTESTATION.md.sig.ots` och programmet `ots` kontrolleras även
tidsstämpeln. Exit-koden är 0 om arkivet godkänns och 1 annars, så kommandot
kan användas i skript och CI.

Utan `--fingerprint` eller `--keyring` godkänns arkivet bara med förbehåll:
signaturen kontrolleras då mot arkivets egen `PUBLIC_KEY.asc`, och det bevisar
inte vem som har signerat.

### Verifiera ett arkiv manuellt

`ATTESTATION.md` innehåller en maskinläsbar filförteckning i samma format som
`sha256sum`, så arkivet kan verifieras med standardverktyg:

```bash
cd arkiv/
gpg --import PUBLIC_KEY.asc
gpg --verify ATTESTATION.md.sig ATTESTATION.md
# Kontrollera alla filer i manifestet:
awk '/^```$/{f=0} f; /^```sha256sums$/{f=1}' ATTESTATION.md | sha256sum --strict -c -
# Om ATTESTATION.md.sig.ots finns:
ots verify ATTESTATION.md.sig.ots
```

**Viktigt:** att signaturen stämmer mot den medföljande `PUBLIC_KEY.asc`
bevisar inte vem som har signerat. Jämför nyckelns fullständiga fingeravtryck
(`gpg --fingerprint`) med fingeravtrycket i nyckelkontraktet.

Formatet är beskrivet i [docs/manifest-format.md](docs/manifest-format.md),
så att även andra program kan verifiera och skapa kompatibla arkiv.

---

## 👩‍💻 För utvecklare

### Bygga

```bash
go build ./...
# Med versionsnummer (syns i --version och i manifestets generator-fält):
go build -ldflags "-X github.com/Holatae/docctl/internal/app.version=v1.0.0" .
```

### Tester

```bash
go test ./...
# Fullständig testmiljö med typst, pandoc och LibreOffice:
docker build -t docctl-test . && docker run --rm docctl-test
```

GitHub Actions (`.github/workflows/ci.yml`) kör `gofmt`, `go vet`, `go build`
och testerna i Docker-imagen för varje PR mot `dev` och `main`.

### Paketöversikt

| Paket | Ansvar |
|---|---|
| `internal/app` | Kärnlogik: build-pipeline, försegling, config, hjälpfunktioner |
| `internal/tui` | Terminal UI — state machine (Bubble Tea) + formulär (Huh) |
| `internal/keys` | EdDSA-nyckelgenerering, listning och upplåsning (ProtonMail/go-crypto) |
| `internal/assets` | Inbäddade Typst-mallar via `embed.FS` |
| `pkg/seal` | Publikt Go-API för försegling, oberoende av docctl:s mappstruktur |

### Använda seal från egen Go-kod

```go
import "github.com/Holatae/docctl/pkg/seal"

res, err := seal.Seal("leverans/", seal.NewEntitySigner(entity), seal.Options{
	ZIPPath: "leverans.zip",
	OTS:     true,
	Exclude: func(rel string) bool { return strings.HasSuffix(rel, ".tmp") },
})
```

Ett arkiv verifieras med `seal.Verify(path, seal.VerifyOptions{...})`, som
returnerar en `*seal.Report`. Manifestet kan tolkas med `seal.ParseManifest`.

`Signer` är ett gränssnitt, så signeringen kan göras med en
`*openpgp.Entity` (`NewEntitySigner`), via gpg (`NewGPGSigner`) eller med en
egen implementation. `Seal` skriver ingenting till stdout; sätt `Options.Log`
för att få förloppsmeddelanden.

### Dokumentpipeline

```
Markdown (YAML-frontmatter)
    ↓ pandoc (med pandoc_klister.typ)
Typst-kod
    ↓ typst compile
PDF/A-2B  →  arkiv/{namn}.pdf
    (+ pandoc separat för HTML och DOCX)

FODT
    ↓ libreoffice --headless
PDF/A-2   →  arkiv/{namn}.pdf
    (+ LibreOffice → temporär ODT → pandoc för HTML; källfilen kopieras till arkiv/)
```
