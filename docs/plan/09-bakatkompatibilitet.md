# 9. Bakåtkompatibilitet och migrering

## 9.1 Principer

1. **Varje arkiv som docctl någonsin har förseglat ska gå att verifiera med
   varje framtida version.** Verifieringskod för v0, v1 och v2 tas aldrig
   bort och ändras bara för att rätta fel.
2. **Signerat material skrivs aldrig om.** Vid migrering följer bytes med
   oförändrade, och en ny struktur läggs utanpå.
3. Nya versioner skriver det nya formatet. Att skriva äldre format är
   tillåtet bara så länge det behövs (se nedan).

## 9.2 Format

| Format | Skrivs av | Läses och verifieras | Efter v3 |
|---|---|---|---|
| v0 (äldre lista, utan metadata) | Ingen sedan v1 | Ja, med en varning | Verifieras, skrivs inte |
| v1 (en signerare, `ATTESTATION.md` + `.sig`) | `seal` | Ja | `seal` fortsätter skriva v1 tills vidare. Det är det enklaste formatet för en person, och gpg-verifieringen är trivial. Beslut: se 12 |
| v2 (flera signerare, gemensamt manifest) | `seal prepare/sign` | Ja | Skrivs inte längre när v3 finns. v3 med en attestering täcker samma behov |
| v3 (manifest och attesteringar) | Allt nytt | Ja | – |

Formatet identifieras som i dag: med `format-version` i metadatablocket och
genom att filen `MANIFEST.md` finns i roten (v3). `ParseManifest` behålls,
och `ParseAttestation` läggs till.

## 9.3 Nya regler som påverkar äldre arkiv

| Ändring | Påverkan på gamla arkiv |
|---|---|
| Hård tolkning av återkallelser (05 K2) | En signatur med en nyckel som har återkallats utan skäl eller med `NoReason` kan gå från *Godkänd* till *Underkänd* eller *Kan inte fastställas*. Det är en avsedd skärpning, och rapporten förklarar varför |
| Resultat med tre utfall | `OK()` behålls i API:et. CLI:ts exit-kod förblir 0 eller 1, där 1 gäller både underkänd och "kan inte fastställas" med `--strict`. Ändring av standardbeteendet: se 12 |
| Avvisning av SHA-1 | Docctl har aldrig skrivit SHA-1. Gpg-signaturer med SHA-1 (ovanligt) underkänns |

## 9.4 Migrering av befintliga arbetsytor (lokalt)

- Nyckelförrådet flyttas från `.keys/` till `UserConfigDir/docctl/keys/`.
  Det sker efter fråga, och `.keys/` döps om till `.keys.migrerad` i stället
  för att raderas.
- Kryptering om till Argon2 sker vid nästa upplåsning, efter fråga.
- `.tooling/config.yaml` påverkas inte.

## 9.5 Import av befintliga arkiv till servern

`docctl serve import <arkiv-mapp|zip>` eller *Handlingar → Importera*:

1. Verifiera arkivet med `pkg/seal`. Om det underkänns importeras det inte,
   utom med en uttrycklig flagga som markerar det som "underkänt vid
   import".
2. Skapa `document` och `document_version`. Filerna läggs i blob-lagret,
   och manifestet i v1 eller v2 sparas **oförändrat** som versionens
   manifestblob.
3. Skapa en `attestation` av typen `äldre-försegling` (v1) eller
   `äldre-flera-signerare` (v2). Den hänvisar till den ursprungliga
   `ATTESTATION.md` och de ursprungliga signaturerna och OTS-filerna, med
   bytes oförändrade.
4. Signerare kopplas till personer om fingeravtrycket finns i
   nyckelregistret, annars som "okänd signerare (fingeravtryck X)".
5. Lägg till en händelse "importerad" med källans SHA-256.
6. Exporten av en importerad version ger det **ursprungliga** formatet
   tillbaka, byte för byte, så att gamla verifieringsrutiner fortsätter att
   fungera. Nya attesteringar (till exempel en arkivattestering) läggs i en
   v3-struktur bredvid:

```
paket/
├── ATTESTATION.md, ATTESTATION.md.sig, PUBLIC_KEY.asc, …   (original v1, orört)
├── MANIFEST.md     ← nytt v3-manifest som omfattar samma filer + originalets ATTESTATION.md, .sig och PUBLIC_KEY.asc
└── attesteringar/2031-02-10-arkiv/…
```

En arkivattestering över ett äldre arkiv binder alltså även den gamla
signaturen. Det är så förnyad attestering (05 §5.6.4) fungerar.

## 9.6 Kompatibilitet i API och CLI

- Befintliga CLI-kommandon och flaggor behålls. `--pin` tas bort i nästa
  större version efter en varning, som redan finns.
- `pkg/seal` följer semver. Formatversion 3 är ett tillägg, och
  befintliga exporterade funktioner ändrar inte beteende utom genom den
  dokumenterade skärpningen av revokationspolicyn.
