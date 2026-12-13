# 2. Kritisk granskning av förslaget

Bedömning per förslag: **Lämpligt**, **Lämpligt med ändring**, **Avråds** eller
**Behöver utredas**.

## 2.1 Inriktning och principer

| Förslag | Bedömning |
|---|---|
| Fokus på signering och arkivering av befintliga handlingar | **Lämpligt.** Bygg-pipelinen (pandoc, Typst, LibreOffice) står för de tyngsta externa beroendena. Den behålls men ska inte vara ett krav för servern |
| Principerna (få beroenden, självhostat, nyckelkontroll, oberoende verifiering, öppna format) | **Lämpligt.** De stämmer med dagens design och används som avgörande kriterier i resten av underlaget |
| Både enskilda användare och organisationer | **Lämpligt.** Lokalt läge och organisationsläge delar kryptografi, format och lagring (SQLite). Skillnaden är autentisering och vilka funktioner som visas (se 03 §3.5) |

## 2.2 Teknikstack

| Förslag | Bedömning |
|---|---|
| Go | **Lämpligt.** |
| Gin | **Avråds.** `net/http` i Go 1.22+ har routing med metod- och sökvägsmönster (`mux.HandleFunc("POST /api/cases/{id}/signatures", …)`). Det vi skulle använda av Gin (middleware, JSON-bindning) är några tiotal rader egen kod. Ett beroende mindre gör säkerhetsgranskningen enklare. Vill man ändå ha ett ramverk är `chi` ett mindre ingrepp än Gin |
| React + TypeScript + Vite | **Lämpligt.** Vite ger statiska filer som kan bäddas in med `go:embed` |
| Astryx | **Lämpligt med risk.** Kontrollerat: Metas designsystem, npm-paket `@astryxdesign/core`, MIT-licens, kräver React 19 och StyleX, och har tillgänglighet och mörkt tema. Det är **i beta** och släpptes publikt i juni 2026. Lås versionen och använd komponenterna via ett tunt eget lager (`web/src/ui/`) så att ett byte blir möjligt. Utvärdera med en prototyp av dokumentvyn innan beslutet tas (se 12) |
| En binär med `go:embed` | **Lämpligt.** Slutanvändaren behöver varken Node eller en separat webbserver |
| Modulär monolit | **Lämpligt.** Mikrotjänster ger bara driftkostnad för en förening |
| SQLite för metadata, filer för dokument och bevis | **Lämpligt.** Använd `modernc.org/sqlite` (ren Go, utan CGO) så att binären blir statisk. Se 04 |

## 2.3 Driftlägen

| Förslag | Bedömning |
|---|---|
| `docctl ui` startar en lokal webbserver och en webbläsare | **Lämpligt med ändring.** En lokal webbserver med åtkomst till privata nycklar är en attackyta (DNS-rebinding, CSRF från andra flikar). Kräver en engångstoken, kontroll av `Host` och `Origin`, ingen CORS och bindning till 127.0.0.1 (se 03 §3.5) |
| `docctl serve` och en OCI-container | **Lämpligt.** |
| En organisation per instans | **Lämpligt.** Multi-tenancy ger inga fördelar för målgruppen |

## 2.4 Användare och behörigheter

| Förslag | Bedömning |
|---|---|
| Lokala konton, sessioner, 2FA, inbjudningar, avaktivering | **Lämpligt.** Se 03 §3.6 |
| Återställning av konton | **Lämpligt med ändring.** Bygg den utan krav på SMTP: administratören kan lämna över en engångslänk. Återställning ska aldrig ge åtkomst till nycklar, och det följer av sig självt om servern aldrig har några privata nycklar |
| OIDC i framtiden | **Senare.** Förbered genom att skilja konto och inloggningsmetod åt i datamodellen. Mer behövs inte |
| Separera Person, Konto, Kryptografisk identitet, Nyckel, Befattning, Behörighet | **Lämpligt.** Se 04 |
| Fem roller | **Förenkla till tre:** Administratör, Handläggare, Läsare. "Undertecknare" är ingen behörighet. Den följer av att personen har en bekräftad nyckel och är tilldelad ett ärende. "Arkivansvarig" är en *befattning* med befogenhet att göra arkivattesteringar, inte en behörighet i appen |

## 2.5 Dokumenthantering

| Förslag | Bedömning |
|---|---|
| Handling, version och attestering som skilda saker | **Lämpligt, och den viktigaste ändringen i formatet.** Se formatversion 3 i 05 |
| Godtyckliga filformat | **Lämpligt.** Formatet hashar redan bytes utan att tolka dem |
| Bestyrkande av kopia | **Behöver utvecklas.** En digital kopia är bitidentisk med originalet. Ett "bestyrkande" blir då en *arkivattestering* ("versionen med manifesthash X har funnits oförändrad i arkivet sedan T"), plus OTS. Bestyrkande av *pappers*kopior eller skanningar är en annan sak: ett nytt dokument som attesteras ("skanningen överensstämmer med originalet"). Båda kan uttryckas med attesteringstyper |
| Sökning | **Lämpligt med avgränsning.** I MVP söks metadata med SQLite FTS5. Fulltextsökning i PDF-innehåll kräver textutvinning och läggs i ett senare skede |

## 2.6 Kryptografi och tillit

| Förslag | Bedömning |
|---|---|
| Behålla avskilda OpenPGP-signaturer och `ATTESTATION.md` | **Lämpligt.** |
| OTS per signatur | **Lämpligt.** v2 gör redan detta |
| Organisationsnyckel offline med undernycklar på servern | **Lämpligt med en viktig precisering.** I OpenPGP kan bara primärnyckeln göra tredjepartscertifieringar. Det servern ska signera med en undernyckel måste därför vara *dokumentsignaturer* (stämplar), inte nyckelcertifieringar. Identitetsbindningar görs offline. Se 05 §5 |
| Organisationsstämplar | **Lämpligt.** De ska visuellt och semantiskt skiljas från personliga underskrifter (en egen attesteringstyp och ett eget nyckelregister) |
| Fysisk registreringshandling plus bevis på nyckelinnehav | **Lämpligt.** Se 05 §5.3 |
| Offentligt nyckelregister | **Lämpligt med försiktighet.** Fingeravtryck och status, men så lite personuppgifter som möjligt (se 05 §5.5 och 12) |
| Komma så nära AdES som möjligt | **Behöver utredas.** Se 05 §8 |

## 2.7 Lokal signering

| Förslag | Bedömning |
|---|---|
| A – GnuPG | **Lämpligt som tillval.** Det finns redan (`GPGSigner`). Det är det enda rimliga sättet att använda hårdvarunycklar |
| B – egen nyckelhantering | **Lämpligt som standard**, i form av samma binär (`docctl`) och inte ett separat program |
| C – webbläsaren | **Avråds för personliga underskrifter.** Servern levererar koden som ser nyckeln eller signeringsoperationen. Se 08 |
| Webbapp ↔ lokal klient | **Lämpligt med ändring:** ingen localhost-brygga. Klienten kopplas till servern med ett device-flow och arbetar själv mot serverns API. Se 08 §8.5 |
| Offline-export och import | **Lämpligt.** Det är också fallbacken för gpg-användare |

## 2.8 Gränssnitt

| Förslag | Bedömning |
|---|---|
| Fem vyer: Översikt, Handlingar, Signering, Verifiera, Inställningar | **Förenkla till fyra.** Översikt och Signering slås ihop till *Att göra*. Signeringsärenden visas annars i dokumentvyn. Se 07 |
| Gemensam dokumentvy | **Lämpligt.** |

## 2.9 Det som saknas i förslaget

- **Säkerhetskopiering och återställning av servern** som en del av
  driftmodellen, inte bara som ett hot. Se 04 §4.6.
- **Transparens mot servern själv.** Utan en hashkedjad och tidsstämplad
  händelselogg kan en komprometterad server tyst ta bort attesteringar.
  Se 05 §7.
- **Bakdatering.** Signaturens tid sätts av signeraren. Bara OTS ger en
  övre gräns. Det måste påverka hur återkallade nycklar bedöms. Se 05 §2.
- **GDPR.** Publika nycklar och manifest innehåller namn och e-post och
  kan inte raderas ur ett förseglat arkiv. Det behöver hanteras från början.
- **Gallring och bevarandetider.** Det ska inte implementeras nu, men det
  behöver beslutas om arkivet ska kunna gallras.
