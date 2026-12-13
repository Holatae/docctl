# Planeringsunderlag: docctl som system för signering och arkivering

**Status:** Förslag för granskning. Inget av detta är implementerat.
**Datum:** 2026-12-13
**Utgångspunkt:** `dev` @ `209e772` (manifestformat v2 med flera signerare)

Underlaget beskriver hur docctl kan vidareutvecklas från ett CLI/TUI för att
skapa och försegla föreningsdokument till ett självhostat system för
signering, attestering och långtidsarkivering, med ett lokalt läge
(`docctl ui`) och ett organisationsläge (`docctl serve`).

## Läsordning

| Fil | Innehåll |
|---|---|
| [01-nulage.md](01-nulage.md) | Hur docctl fungerar i dag och vad som återanvänds |
| [02-granskning.md](02-granskning.md) | Kritisk granskning av förslaget, punkt för punkt |
| [03-arkitektur.md](03-arkitektur.md) | Moduler, beroenden, driftlägen, embed och lokal webbserver |
| [04-datamodell.md](04-datamodell.md) | SQLite och innehållsadresserade filer, entiteter och livscykler |
| [05-kryptografi-och-tillit.md](05-kryptografi-och-tillit.md) | Bedömning av nuvarande kryptografi, formatversion 3, organisationsnyckel, OTS och oberoende verifiering |
| [06-hotmodell.md](06-hotmodell.md) | Hotmodell och vad som gäller om servern komprometteras |
| [07-granssnitt.md](07-granssnitt.md) | Navigering, arbetsflöden och UX-principer |
| [08-lokal-signering.md](08-lokal-signering.md) | Alternativ A, B och C för personlig signering |
| [09-bakatkompatibilitet.md](09-bakatkompatibilitet.md) | Formatversion 0–2 och migrering |
| [10-teststrategi.md](10-teststrategi.md) | Tester, interoperabilitet och äldre arkiv |
| [11-etapper.md](11-etapper.md) | Etapper: MVP, sådant som förbereds, senare och sådant vi avstår från |
| [12-oppna-fragor.md](12-oppna-fragor.md) | Beslut som behöver fattas innan implementationen börjar |

## De viktigaste slutsatserna

1. **Grunden håller.** Avskilda OpenPGP-signaturer över ett manifest med
   SHA-256-hashar, plus OpenTimestamps, är en bra och portabel konstruktion.
   `pkg/seal` ska utökas, inte skrivas om.
2. **Det finns säkerhetsbrister som ska åtgärdas före allt annat** (etapp 0):
   - privatnyckeln skyddas av en PIN på 6 tecken med svag S2K
   - återkallelser tolkas mjukare än RFC 9580 föreskriver, vilket öppnar för
     bakdaterade signaturer med stulna nycklar
   - privata nycklar ligger i arbetsytan
   - verifieringen har bara två utfall och kan inte säga "kan inte fastställas"
3. **Manifest och attesteringar ska skiljas åt** (formatversion 3). Det är
   förutsättningen för att samma dokumentversion ska kunna attesteras flera
   gånger och vid olika tidpunkter.
4. **Servern ska aldrig kunna skapa en personlig underskrift.** Personliga
   nycklar stannar hos personen. Signering sker i en lokal klient, som är
   samma binär (`docctl`), eller offline med gpg. Signering i webbläsaren
   avråds.
5. **Organisationens huvudnyckel förvaras offline.** Servern har bara en
   undernyckel för stämplar. Identitetsbindningar (nyckelbekräftelser)
   signeras manuellt.
6. **Enklare än föreslaget där det går:**
   - `net/http` i stället för Gin
   - tre roller i stället för fem
   - fyra vyer i stället för fem
   - samma SQLite-lagring i lokalt läge och organisationsläge, en kodväg
7. **Juridiskt** kan systemet närma sig kraven för avancerad elektronisk
   underskrift (eIDAS art. 26), men det är ingen kvalificerad underskrift.
   Flera frågor behöver utredas av någon med juridisk kompetens.

## Hur källhänvisningar anges

Hänvisningar till koden anges som `fil:rad` och gäller commit `209e772`.
Uppgifter om go-crypto gäller `github.com/ProtonMail/go-crypto v1.4.1`.
