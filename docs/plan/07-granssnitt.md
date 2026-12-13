# 7. Användargränssnitt och arbetsflöden

## 7.1 Navigering

Fyra vyer i stället för fem:

| Vy | Innehåll | Lokalt läge |
|---|---|---|
| **Att göra** | Det jag ska signera, mina öppna ärenden, ärenden som väntar på andra och misslyckade tidsförankringar som behöver åtgärdas | Ärenden från anslutna servrar + lokala arkiv som väntar på signatur |
| **Handlingar** | Lista med sökning och filter, och en gemensam dokumentvy | Valda mappar och arkiv |
| **Verifiera** | Dra in en ZIP eller välj en mapp och få ett resultat | Samma |
| **Inställningar** | Profil, nycklar, betrodda nycklar, anslutna servrar. Administration för behöriga (användare, personer, nyckelregister, organisationsnyckel, policy, drift) | Profil, nycklar, betrodda nycklar, servrar |

Översikt och Signering slogs ihop till *Att göra*, eftersom båda svarar på
samma fråga: vad ska jag göra nu? Utgående ärenden syns där och i
dokumentvyn. En separat statistikpanel behövs inte.

Kommandopalett med **Ctrl+K**: hitta handling, verifiera fil, skapa ärende,
byt vy. Alla åtgärder går att nå från tangentbordet.

## 7.2 Dokumentvyn

```
┌──────────────────────────────────────────────────────────────────────┐
│ Årsredovisning 2025                         Version 2 ▾   [Åtgärder ▾] │
│ Kategori: Ekonomi · Diarienr 2026/14 · Låst 2026-03-02                 │
├───────────────────────────────────┬──────────────────────────────────┤
│ Filer                             │ Attesteringar                     │
│  ▸ arsredovisning.pdf   1,2 MB    │  ✔ Fastställande (styrelsen)      │
│  ▸ bilagor/revision.pdf           │     4 av 4 har signerat · 2026-03  │
│                                   │  ✔ Arkivattestering (arkivarie)   │
│                                   │     2031-02-10                    │
│                                   │  ◌ Bestyrkande — väntar på 1      │
├───────────────────────────────────┴──────────────────────────────────┤
│ Historik  ·  Teknisk information ▸                                     │
└──────────────────────────────────────────────────────────────────────┘
```

- **Åtgärder:** ny version, skapa attestering eller ärende, exportera
  arkivpaket, verifiera.
- Klick på en attestering visar text, signerare, status per person,
  tidsbevis och befogenhet i en sidopanel, inte på en ny sida.
- **Teknisk information** kan fällas ut och visar manifestets hash,
  fingeravtryck, signaturtider, OTS-block och nedladdning av råfiler.
- Statusorden är konsekventa i hela appen: *Väntar*, *Signerad*,
  *Godkänd*, *Underkänd* och *Kan inte fastställas*. De visas alltid med
  både ikon och text, inte bara med färg.

## 7.3 Vanliga arbetsflöden och antal steg

**Skapa ett signeringsärende (handläggare):**
1. Handlingar → *Ny handling*. Dra in filerna och ange titel och kategori.
2. *Lås och skapa attestering*. Välj typ, och texten fylls i från en mall
   och kan redigeras. Välj undertecknare från personer med bekräftade
   nycklar. Rollen föreslås från deras befattning.
3. *Skicka*. Ärendet skapas och de berörda får en uppgift och e-post om
   SMTP finns.

**Signera (undertecknare):**
1. Klicka på uppgiften i webben. Knappen *Signera i docctl* visar hur
   klienten öppnas (se 08).
2. Klienten visar filerna och den exakta attesteringstexten och anger att
   "hasharna stämmer med det som ska signeras".
3. Ange lösenfras (eller PIN på hårdvarunyckel) → *Signera*. Klart.

**Verifiera ett arkiv som du fått:**
1. Verifiera → dra in ZIP-filen.
2. En mening överst: "Godkänd: 3 signaturer från Miljöföreningen,
   tidsförankrade 2026-03-02." Därunder listan med kontroller (05 §5.7),
   var och en med ett av tre utfall och en motivering.
3. Vid *Kan inte fastställas*: en förklaring av vad som saknas och vad man
   kan göra, till exempel "Ange organisationens fingeravtryck för att
   kontrollera identiteter".

**Registrera en nyckel (ny medlem i styrelsen):**
1. Inställningar → Nycklar → *Skapa nyckel* (lokalt), med lösenfras och
   utskrift av återkallningscertifikatet.
2. *Registrera hos organisation*: registreringsuttalandet signeras och
   blanketten skapas som PDF.
3. Den fysiska kontrollen görs. Administratören markerar "ID kontrollerad"
   och lägger nyckeln i nästa ceremonipaket.

## 7.4 Säkerhetsåterkoppling

- Säkerhetsproblem visas med en tydlig och begriplig rubrik ("Dokumentet
  har ändrats efter att det signerades") före den tekniska detaljen.
- Skilj på "något är fel" (röd) och "vi vet inte" (gul/neutral). En
  okontrollerad identitet får aldrig se ut som ett fel, men inte heller som
  ett godkännande.
- Inga dialogrutor av typen "Är du säker?" för vanliga åtgärder. Använd
  bara bekräftelser för åtgärder som inte går att ångra (låsa version,
  avbryta ärende, upphäva bekräftelse).

## 7.5 Principer

- Inga dashboards eller statistikkort i MVP.
- Få inställningar. Rimliga standardvärden.
- Ljust och mörkt tema följer operativsystemet och kan ändras i
  Inställningar (Astryx stöder båda).
- Tillgänglighet: WCAG 2.2 AA som mål. Kontrollera Astryx-komponenterna med
  axe i komponenttesterna.
- Svenska i hela gränssnittet. Texterna ligger samlade i en fil så att
  engelska kan läggas till senare utan omskrivning.
- Teknisk terminologi (OpenPGP, hash, OTS) bara i *Teknisk information*.
  I övrigt används orden *underskrift*, *tidsbevis*, *fingeravtryck* och
  *kontrollerad identitet*.
