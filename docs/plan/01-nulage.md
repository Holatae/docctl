# 1. Nulägesanalys

## 1.1 Vad docctl gör i dag

docctl är en Go-binär (Cobra-CLI plus Bubble Tea-TUI) för svenska ideella
föreningar. Arbetsflödet bygger på ett arbetsutrymme på disk:

```
.tooling/          config.yaml, mallar
.keys/             krypterade privata nycklar, återkallningscertifikat, publika nycklar
<Org>/…/<möte>/källor/   Markdown eller FODT + bilagor
<Org>/…/<möte>/arkiv/    byggda filer (PDF/A, HTML, DOCX) + försegling
```

| Funktion | Var | Kommentar |
|---|---|---|
| Bygga dokument | `internal/app/build.go` | pandoc → Typst → PDF/A-2B, eller LibreOffice för FODT. Kräver externa program |
| Försegla (en signerare, v1) | `pkg/seal/seal.go:140` (`Seal`) | `ATTESTATION.md` + `.sig` + `PUBLIC_KEY.asc` (+ `.ots`, ZIP) |
| Flera signerare (v2) | `pkg/seal/multi.go:118` (`Prepare`), `:292` (`Sign`) | Ett gemensamt manifest med signerarlista, `signatures/<FP>.sig` per person |
| Verifiera | `pkg/seal/verify.go` | Mapp eller ZIP (utan uppackning), v0, v1 och v2 |
| Nycklar | `internal/keys/keys.go`, `public.go` | Ed25519 (v4), PIN-skyddad, katalog för andras publika nycklar |
| Nyckelkontrakt | `internal/app/keycontract.go` | PDF via Typst som binder nyckel till person |
| Signering via gpg | `pkg/seal/signer.go:85` (`NewGPGSigner`) | Smartkort och YubiKey via gpg-agent |

## 1.2 Designbeslut som redan är fattade och bör behållas

- **Originalen förändras aldrig.** Signaturen ligger över ett manifest med
  hashar, inte i dokumenten.
- **Avskilda, ASCII-armerade OpenPGP-signaturer av typ 0x00 över exakta
  bytes.** De kan verifieras med `gpg --verify` (testas i
  `pkg/seal/interop_test.go`).
- **Manifestet har en maskinläsbar del** (inhägnade block, `sha256sum`-format)
  och en del för människor. Specen finns i `docs/manifest-format.md`.
- **Sökvägar i NFC med `/`.** Symlänkar och specialfiler avvisas, och filer
  utelämnas aldrig tyst (`pkg/seal/files.go:104`).
- **Atomiska byten.** Temporära filer byts på plats med rename och
  signaturen skrivs sist (`pkg/seal/seal.go:324`).
- **Nyckelns giltighet bedöms vid signaturens skapandetid** och röjda nycklar
  underkänns alltid (`pkg/seal/verify.go:424`, `multi.go:562`).
- **Den medföljande nyckeln betraktas inte som betrodd.** Rapporten varnar
  när inga betrodda fingeravtryck har angetts.
- **Fullständiga fingeravtryck överallt.** Korta ID:n avvisas.
- **`pkg/seal` skriver aldrig till stdout** och är fristående från
  arbetsutrymmet. Det gör paketet återanvändbart för en webbserver.

## 1.3 Vad som återanvänds

| Del | Återanvänds hur |
|---|---|
| `pkg/seal` | Kärnan för alla lägen. Utökas med formatversion 3 och ett verifieringsresultat med tre utfall. v0–v2 behålls oförändrade för verifiering |
| `seal.Signer` | Gränssnittet räcker för lokal klient, gpg och organisationens online-undernyckel |
| `collectFiles`, `ValidatePath`, `IsSystemFile` | Används vid uppladdning och import på servern |
| `VerifyZIP` | Grunden för import av externa arkiv i Verifiera-vyn |
| `internal/keys` | Nyckelgenerering och upplåsning. Lagringsplats och S2K ändras (se 05) |
| `internal/keys/public.go` | Modellen för en katalog av publika nycklar används lokalt. På servern ersätts den av nyckelregistret |
| `keycontract.go` + Typst | Utgångspunkt för registreringsblanketten (se 05 §5) |
| Bygg-pipelinen | Behålls, men är inte en del av servern i MVP |
| TUI | Behålls, men byggs inte ut. Webbgränssnittet blir det primära grafiska gränssnittet |

## 1.4 Det som saknas för målbilden

- Ett begrepp för *handling*, *version* och *attestering* som skilda saker.
  I dag är "arkivmappen" allt på en gång.
- Möjlighet att lägga till attesteringar i efterhand. v2 låser
  signerarlistan när arkivet förbereds.
- Användare, behörigheter, ärenden och historik.
- Organisationens kryptografiska identitet och bekräftelser av personers
  nycklar.
- OTS-verifiering utan Python-klienten och med ett tydligt statusbegrepp.
- Ett verifieringsresultat som skiljer på "underkänd" och "kan inte
  fastställas".
