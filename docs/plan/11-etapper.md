# 11. Prioriterad implementationsplan

Varje etapp ska ge något användbart och kunna levereras för sig. Varje
punkt nedan är tänkt som ett eller några GitHub-issues och en PR mot `dev`.

## Etapp 0: säkerhetsförbättringar i kärnan

*Mål: åtgärda de kända bristerna innan något nytt byggs ovanpå.*

1. Revokationspolicy enligt RFC 9580 (05 K2), med tester. Ändra det
   förgenererade återkallningscertifikatet till `KeyCompromised` och lägg
   till `key revoke --reason retired`.
2. Argon2 S2K, AEAD och lösenfras för nya nycklar. Kryptering om vid
   upplåsning (05 K1).
3. Flytta nyckelförrådet till `UserConfigDir` med migrering (05 K3).
4. Resultatmodell med tre utfall och separata kontroller i `pkg/seal`.
   CLI-utdata och `--strict` (05 §5.7.1).
5. Uttrycklig avvisning av svaga hashar. En `.sig` får bara innehålla ett
   signaturpaket. Gränser för ZIP-läsning.
6. Golden-arkiv v0–v2 och utökade interop-tester (10).
7. Användar-ID utan e-post som standard.

## Etapp 1: formatversion 3 och OTS i Go

1. `docs/manifest-format.md`: specifikation av v3 (MANIFEST, ATTESTATION,
   signerarlista, typer, `org/`, bevisindex).
2. `pkg/seal`: `BuildManifest`, `Attest` (skapa attestering), `SignAttestation`,
   `VerifyPackage` (v0–v3).
3. `pkg/ots`: tolkning, verifiering mot blockhuvud, stämpling och
   uppgradering mot kalendrar. Utvärdera `nbd-wtf/opentimestamps` först.
4. CLI: `docctl attest`, `docctl sign`, `docctl ots upgrade` och `verify`
   med v3.
5. Registreringsuttalande och utökad blankett (05 §5.3, utan
   organisationsbekräftelse än).

## Etapp 2: lokalt webbgränssnitt (`docctl ui`)

1. `web/` (Vite, React, TS och Astryx) med platshållaren för embed, och
   frontend-CI.
2. `internal/store`: schema, migreringar, blob-lager, `backup` och `fsck`.
   Lagringen byggs här eftersom det lokala läget också använder SQLite
   (12, B10).
3. `internal/web` för lokalt läge: säkerhetsmodellen i 03 §3.5.
4. Vyer: Verifiera (dra in arkiv), Inställningar → Nycklar och betrodda
   nycklar, Handlingar (importera eller öppna arkiv och arbetsutrymmen,
   versioner, attestera, signera lokalt med flera signerare).
5. Prototyp av dokumentvyn som beslutsunderlag för Astryx (12).

**Första användbara version för enskilda användare efter etapp 2.**

## Etapp 3: organisationsläge, MVP (`docctl serve`)

1. Utöka `internal/store` med tabellerna för organisationsläget.
2. Konton, sessioner, TOTP, inbjudningar, avaktivering och tre roller.
3. Personer och nyckelregistrering: uppladdning av registreringsuttalande
   och markering "ID kontrollerad" (bekräftelsen signeras i etapp 4).
4. Handlingar, versioner, låsning, attesteringar och ärenden (krav: "alla
   listade" och "minst N").
5. Signering via exporterat underlag och importerad signatur. Servern
   verifierar med `pkg/seal`.
6. OTS-jobb: stämpling och uppgradering.
7. Export av arkivpaket och import av v1/v2-arkiv.
8. Händelselogg med hashkedja.
9. OCI-image och drifthandledning.
10. Parkoppling av klienten och *Att göra* från servern i `docctl ui` (08 §8.5).

**Första användbara version för organisationer efter etapp 3.** MVP = etapp 0–3.

## Etapp 4: organisationens identitet

1. Organisationens primärnyckel och undernyckel S, ceremoni-CLI
   (`docctl org sign-requests`).
2. Nyckelbekräftelser, upphävanden och befattningsintyg. Deras plats i
   exporterade paket. Kontroll av identitet och befogenhet i verifieringen.
3. Signeringspolicy som en signerad och versionerad handling.
4. Organisationsstämplar, bevisindex vid export och loggankare med OTS.
5. Publikt nyckelregister.

## Etapp 5: senare

- Passkeys (WebAuthn) och OIDC.
- Fulltextsökning i dokumentinnehåll.
- Förnyad attestering som stöds av ett verktyg (rutin plus påminnelse).
- v6-nycklar och postkvantsignaturer när GnuPG och go-crypto har stabilt
  stöd.
- Deep-link-hanterare (`docctl://`) per operativsystem.
- Utreda andra signaturmetoder, i första hand BankID och på sikt EU:s
  identitetsplånbok (05 §5.2.1): avtal, kostnad, personnummer i arkiven,
  långtidsverifiering.
- Engelsk översättning av gränssnittet.

## Förbereds arkitekturmässigt redan nu (men byggs inte)

| Förberedelse | Kostnad nu |
|---|---|
| `account_login` för OIDC | En tabell |
| `attestation-type` och `policy-sha256` i formatet | Två fält |
| `organization-fingerprint` i attesteringen | Ett fält |
| Fingeravtryck med 64 tecken (v6) | Stöds redan |
| `org/`-mappen i paketet | En rad i specen |
| Krav på ärenden som en tabell med typ | Två typer i stället för hårdkodad logik |
| Signerare som `<metod>:<id>` och regeln att okänd metod ger *Kan inte fastställas* | Ett prefix och en mening i specen. Gör att BankID eller liknande kan läggas till utan ny formatversion |

## Vi avstår från

| Funktion | Skäl |
|---|---|
| Multi-tenancy | Ingen tydlig nytta. Kör en instans per organisation |
| Mikrotjänster, meddelandeköer, Redis | Ger bara driftkostnad |
| PostgreSQL som krav | SQLite räcker |
| Privata nycklar på servern (signering på servern eller nyckeldeponering) | Strider mot grundprincipen |
| Personlig signering i webbläsaren | Se 08 §8.4 |
| PAdES och signaturer inbäddade i PDF:er | Ändrar originalen. Formatet låser oss vid PDF. Kan utredas separat om mottagare kräver det |
| Egna kryptografiska primitiver | Använd go-crypto och stdlib |
| Egen blockkedja eller "ledger" utöver OTS | OTS ger tidsförankring. En hashkedjad logg räcker för transparens |
| Arbetsflödesmotor, BPMN, sekventiella godkännandekedjor | "Alla" och "minst N" täcker föreningars behov |
| Redigering eller samarbete i dokument i webbläsaren | Utanför syftet. Handlingarna skapas i andra verktyg |
| Integration med operativsystemets nyckellager | Ger inget säkerhetsvärde för OpenPGP (08 §8.3) |
| Webbläsartillägg för signering | Separat distributionsspår och nyckellagring i webbläsaren (08 §8.4b) |
| Påståenden om att systemet ger kvalificerade underskrifter (QES) | Det gör det inte |
| Dashboards och statistik | Avvisas i principerna för gränssnittet |
