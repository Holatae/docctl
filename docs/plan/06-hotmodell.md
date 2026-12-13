# 6. Hotmodell och säkerhetsanalys

## 6.1 Tillgångar

| Tillgång | Varför den är värdefull |
|---|---|
| Personliga privata nycklar | Den som har dem kan skapa underskrifter i personens namn |
| Organisationens primärnyckel | Den som har den kan bekräfta falska identiteter och befogenheter |
| Organisationens stämpel-undernyckel | Den som har den kan skapa falska kvitton och stämplar |
| Dokument (konfidentialitet) | Kan innehålla personuppgifter och interna beslut |
| Bevismaterial (integritet och tillgänglighet) | Signaturer, OTS-bevis och attesteringar |
| Händelselogg | Visar vad som har hänt och när |
| Konton och sessioner | Ger åtkomst till dokument och möjlighet att skapa ärenden |

## 6.2 Aktörer

- En utomstående angripare på internet, mot servern.
- En komprometterad organisationsserver (root på värden).
- En illvillig eller komprometterad administratör.
- En illvillig användare med ett vanligt konto.
- En angripare på användarens dator (skadlig kod, en annan lokal användare,
  en webbsida i webbläsaren).
- En illvillig avsändare av ett arkiv som ska verifieras.
- Den som har en stulen eller kopierad nyckelfil.

## 6.3 Vad som kräver förtroende för servern

| Egenskap | Kräver att servern är ärlig? |
|---|---|
| En personlig underskrift är äkta | **Nej.** Servern har aldrig privata nycklar och kan inte skapa signaturer |
| Undertecknaren såg rätt dokument | **Nej**, om den lokala klienten används: klienten räknar själv ut hasharna och visar filerna lokalt. **Ja** vid förhandsgranskning i webbläsaren |
| Rätt person står bakom nyckeln | **Nej.** Nyckelbekräftelser signeras offline med primärnyckeln |
| Arkivet är oförändrat sedan signeringen | **Nej.** Hashar och signaturer kontrolleras oberoende |
| Signaturen fanns senast vid tid T | **Nej.** OTS och Bitcoin |
| Organisationsstämplar är äkta | **Ja.** Undernyckeln S finns på servern |
| Inga attesteringar har tagits bort | **Delvis.** Det kan upptäckas med loggankare och bevisindex, men inte förhindras |
| Dokument hålls hemliga | **Ja.** Servern lagrar dokumenten i klartext |
| Ärenden visar rätt personer och rätt texter | **Ja** när ärendet skapas, men undertecknaren läser och signerar själv exakt den text som signeras |
| Tillgänglighet | **Ja.** Därför behövs export och säkerhetskopior |

## 6.4 Hot och åtgärder

| # | Hot | Åtgärd | Restrisk |
|---|---|---|---|
| H1 | **Servern komprometteras** | Inga privata personnycklar på servern. Primärnyckeln offline. Klienten verifierar hashar. Loggen är hashkedjad och förankrad med OTS. Regelbunden export offline | Falska stämplar tills S återkallas. Dokument läcker. Senaste attesteringar kan döljas |
| H2 | **Illvillig administratör** | Administratören kan hantera konton och behörigheter men **kan inte**: skapa signaturer, bekräfta nycklar (kräver primärnyckeln), ändra låsta versioner (trigger plus hash), radera händelser (hashkedja). Alla administratörsåtgärder loggas. Rekommendation: certifieringsnyckeln förvaras av någon annan än serveradministratören | En administratör med root kan radera data. Det upptäcks genom loggankare och exporter |
| H3 | **Stulen personlig nyckel** | Argon2 och en lösenfras gör att filen inte går att använda utan lösenfrasen. Ett hårt återkallningscertifikat, och upphävande av bekräftelsen. OTS sätter en tidsgräns för vilka signaturer som kan ha skapats av tjuven | Signaturer mellan stölden och återkallelsen. Bakdatering motverkas av en hård återkallelse (K2) |
| H4 | **Manipulerade dokument** | SHA-256 i manifestet och signaturen | – |
| H5 | **Utbytt publik nyckel** (i arkivet eller på servern) | En medföljande nyckel är aldrig betrodd. Identiteten kräver ett fingeravtryck som användaren angett eller en nyckelbekräftelse från ett betrott organisationsfingeravtryck | Om användaren litar på fel organisationsfingeravtryck. Därför publiceras det på flera ställen |
| H6 | **Manipulerad nyckelhistorik** (servern ljuger om när en nyckel bekräftades eller spärrades) | Registerutgåvor är signerade med primärnyckeln, hashkedjade och har OTS | Mellan två utgåvor gäller bara loggankaret |
| H7 | **Borttagna signaturer eller bevis** | Signerarlistan gör att en saknad signatur upptäcks. Ett bevisindex och en kedja av attesteringar finns. Se 05 §5.2 | En hel attestering i ett ensamt paket |
| H8 | **Obehörig åtkomst till dokument** | Sessioner, 2FA, behörigheter och sekretessnivå. TLS. Alla API-anrop behörighetskontrolleras på serversidan per objekt (test för varje endpoint) | Kryptering i vila sköts av värdens disk och ingår inte i MVP |
| H9 | **Skadligt importerat arkiv** | Strömmande hashning. Gränser för antal poster, total storlek och komprimeringsgrad. Inga sökvägar från ZIP används för att skriva till disk (import läggs i blob-lagret, adresserat med hash). OpenPGP-paket läses med storleksgräns. Dokument visas aldrig inline med serverns ursprung (se H12) | Fel i go-crypto eller ZIP-läsaren. Håll beroenden uppdaterade och fuzza |
| H10 | **Manipulerad attesteringstext** (servern visar en text och låter signera en annan) | Klienten visar texten ur exakt den `ATTESTATION.md` som signeras och kontrollerar `manifest-sha256` mot filer som den själv har hashat | Om användaren signerar i webbläsaren, vilket avråds |
| H11 | **Den lokala webbservern** | Se 03 §3.5: 127.0.0.1, token, kontroll av Host och Origin, CSP, rotmappar | Skadlig kod med samma användarrättigheter kan alltid läsa filer. Lösenfrasen skyddar nyckeln |
| H12 | **XSS via uppladdade dokument** | Filer levereras med `Content-Disposition: attachment` eller från en separat origin (en underdomän för innehåll) med `X-Content-Type-Options: nosniff` och en sandboxad CSP. PDF:er förhandsgranskas inte i serverns origin | – |
| H13 | **Kommunikation mellan server och klient** | TLS. Klienten parkopplas med ett device flow och får en egen token med begränsad räckvidd (bara läsa tilldelade ärenden och ladda upp signaturer), som kan återkallas per enhet. Servern verifierar varje uppladdad signatur | En stulen klienttoken kan läsa tilldelade dokument men inte signera |
| H14 | **Säkerhetskopior** | Säkerhetskopior innehåller dokument och sessionshashar men inga privata nycklar (utom S om den finns i datakatalogen, så lägg den utanför eller kryptera den). Rekommendera krypterade säkerhetskopior (restic) | – |
| H15 | **Lösenordsattacker** | argon2id, hastighetsbegränsning, 2FA för administratörer, lista över vanliga lösenord | – |
| H16 | **Leveranskedjan** (npm, Go-moduler) | Få beroenden. Låsta versioner (`go.sum`, `package-lock.json`). `govulncheck` och `npm audit` i CI. Reproducerbara byggen och signerade releaser med en egen nyckel | Frontendens beroendeträd är stort. Det är ett skäl till att aldrig hantera privata nycklar i webbläsaren |

## 6.5 Vad en administratör ska och inte ska kunna göra

| Kan | Kan inte |
|---|---|
| Bjuda in, avaktivera och återställa konton | Signera i någons namn |
| Tilldela roller | Bekräfta nycklar eller befattningar (kräver primärnyckeln) |
| Konfigurera servern | Ändra eller radera en låst version eller en attestering via appen |
| Exportera allt | Radera händelser via appen |
| Starta ett offline-ceremoni-paket | Dölja sina egna åtgärder i loggen |

## 6.6 Säkerhetsrutiner som ska dokumenteras för användarna

- Hur och var organisationens fingeravtryck publiceras.
- Var primärnyckeln förvaras och vem som har tillgång till den
  (rekommendation: två personer).
- Vad man gör vid förlorad nyckel, intrång på servern och byte av styrelse.
- Hur ofta export och säkerhetskopiering ska göras och hur de kontrolleras.
