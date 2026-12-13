# 12. Öppna frågor och beslut

Frågorna är sorterade efter när beslutet behövs. Varje fråga har en
rekommendation.

## Behövs före etapp 0

| # | Fråga | Rekommendation |
|---|---|---|
| B1 | Ska PIN ersättas med lösenfras (minst 12 tecken) för nya nycklar? | Ja. En PIN på 6 tecken skyddar inte en läckt nyckelfil |
| B2 | Ska tolkningen av återkallelser skärpas enligt RFC 9580, även om några gamla arkiv då kan få ett annat utfall? | Ja. Det är en avsiktlig säkerhetsrättelse och ska dokumenteras i release notes |
| B3 | Ska e-post tas bort ur användar-ID för nya nycklar? | Ja, med e-post som tillval |
| B4 | Ska `verify` utan betrott fingeravtryck ge exit-kod 1 (kan inte fastställas) som standard, eller bara med `--strict`? | Bara med `--strict` under en övergångsperiod, därefter som standard |

## Behövs före etapp 1

| # | Fråga | Rekommendation |
|---|---|---|
| B5 | Ska `seal` (en signerare) fortsätta skriva v1, eller ska allt nytt bli v3? | Behåll v1 för `seal --dir` lokalt (enkelt, gpg-vänligt). Allt som rör attesteringar och servern blir v3 |
| B6 | Ska OTS-verifieringen ske i Go (nytt beroende eller egen kod) i stället för med Python-klienten? | Ja |
| B7 | Vilken källa för blockhuvuden ska vara standard? | Två oberoende Esplora-tjänster med jämförelse, och en egen nod som tillval. Rapporten anger alltid källan |

## Behövs före etapp 2

| # | Fråga | Rekommendation |
|---|---|---|
| B8 | Gin eller `net/http`? | `net/http` |
| B9 | Godtas Astryx i beta? | Ja, med låst version, ett eget komponentlager och ett beslut efter en prototyp av dokumentvyn. Alternativ om prototypen inte håller: Radix eller React Aria med egen styling |
| B10 | ~~Ska det lokala läget klara sig utan databas?~~ | **Beslutat:** lokalt läge använder också SQLite, med samma lagring som servern (03 §3.5) |

## Behövs före etapp 3

| # | Fråga | Rekommendation |
|---|---|---|
| B11 | Tre roller (administratör, handläggare, läsare) i stället för fem? | Ja |
| B12 | Ska SMTP vara valfritt? | Ja. Länkar kan lämnas över manuellt |
| B13 | Får en person ha flera aktiva nycklar samtidigt (till exempel en gpg-hårdvarunyckel och en docctl-nyckel)? | Ja, men varje nyckel registreras och bekräftas för sig |
| B14 | Behövs sekretessnivån "begränsad" i MVP, eller räcker det att alla inloggade ser allt? | Ta med den. Det är billigt och skyddar personuppgifter |
| B15 | Ska servern lagra dokument krypterade i vila? | Nej i MVP. Hänvisa till diskkryptering på värden |

## Behövs före etapp 4

| # | Fråga | Rekommendation |
|---|---|---|
| B16 | Hur mycket offline-ceremoni klarar en typisk förening? | Nyckelbekräftelser samlas och signeras vid styrelsemöten. Befattningsintyg en gång om året. Bekräfta med en eller två föreningar |
| B17 | Vem förvarar organisationens primärnyckel? | Två personer, och någon annan än serveradministratören |
| B18 | Vilka personuppgifter får registret innehålla? | Fingeravtryck, pseudonymt ID och status. Namn bara med samtycke. Kräver juridisk bedömning |
| B19 | Ska registret och organisationens fingeravtryck publiceras på en webbplats som organisationen styr, oberoende av docctl-servern? | Ja. Det är ett krav för att verifieringen ska vara oberoende |
| B20 | ~~Ska ett webbläsartillägg för signering byggas?~~ | **Beslutat:** nej. Formatet lämnas öppet för andra signaturmetoder (05 §5.2.1) |
| B21 | Om BankID eller liknande införs: får personnummer förekomma i arkiverade signaturer? | Avgör innan en sådan metod byggs. Det kan inte ändras i efterhand |

## Juridiska utredningar (parallellt, extern kompetens)

| # | Fråga |
|---|---|
| J1 | Hur långt uppfyller konstruktionen kraven i eIDAS art. 26, och vad saknas? |
| J2 | Vilka typer av handlingar har formkrav som utesluter detta system (till exempel egenhändig underskrift eller kvalificerad underskrift)? |
| J3 | ~~ÅRL, Bolagsverket, banker och liknande~~ **Beslutat:** utanför målet. Mottagare med fasta krav får det de kräver, och docctl arkiverar resultatet (05 §5.8) |
| J4 | GDPR: rättslig grund för registret och för namn i signerade arkiv som inte kan raderas, och informationsplikt mot den som registrerar en nyckel |
| J5 | Vilka dokumenterade rutiner (policy, ID-kontroll) som behövs för att bevisvärdet ska bli högt |

## Bekräftade antaganden

- En organisation per instans. **Bekräftat.**
- Dokumentmängden ryms på en liten VPS (cirka 2 GB RAM, 20 GB lagring).
  **Bekräftat.** Se dimensioneringen i 03 §3.6.
- Undertecknarna kan installera ett program (`docctl`) på sin dator.
  **Bekräftat.** En lösning i webbläsaren är önskvärd om den går att göra
  säker. Webbläsartillägg är avfärdade (B20), och signering med WASM från
  servern avråds. Formatet lämnas i stället öppet för andra
  signaturmetoder, till exempel BankID (05 §5.2.1).

## Antaganden som bör bekräftas

- Etappordningen i [11-etapper.md](11-etapper.md) stämmer, särskilt att
  säkerhetsrättelserna (etapp 0) kommer före webbgränssnittet.
