# Manifestformat för förseglade arkiv

**Formatversion:** 1 (en signerare) och 2 (flera signerare, avsnitt 9)

Det här dokumentet beskriver hur ett arkiv som förseglats med docctl är
uppbyggt, så att andra program kan verifiera eller skapa kompatibla arkiv utan
att använda docctl. Referensimplementationen finns i
[`pkg/seal`](../pkg/seal) (`Seal` och `ParseManifest`).

Nyckelorden MÅSTE, SKA, FÅR INTE, BÖR och FÅR används i samma betydelse som
MUST, SHALL, MUST NOT, SHOULD och MAY i RFC 2119.

## 1. Filer i ett förseglat arkiv

Ett förseglat arkiv är en mapp (eller ett ZIP-arkiv med samma innehåll) med
dokumentfilerna och följande filer i roten:

| Fil | Innehåll | Krävs |
|---|---|---|
| `ATTESTATION.md` | Manifestet (avsnitt 2–4) | Ja |
| `ATTESTATION.md.sig` | Avskild OpenPGP-signatur över manifestet (avsnitt 5) | Ja |
| `PUBLIC_KEY.asc` | Signerarens publika nyckel (avsnitt 6) | Ja |
| `ATTESTATION.md.sig.ots` | OpenTimestamps-bevis över signaturen (avsnitt 7) | Nej |

Namnen gäller bara i arkivets rot. En fil som heter `ATTESTATION.md` i en
undermapp är en vanlig dokumentfil.

## 2. Kodning

- Manifestet MÅSTE vara UTF-8 utan BOM.
- Radslut MÅSTE vara LF (`\n`). Manifestet FÅR INTE innehålla CR (`\r`).
- Manifestet SKA avslutas med en radbrytning.

Signaturen gäller manifestets exakta bytes, så en ändring av radslut (till
exempel `core.autocrlf` i git) gör signaturen ogiltig. docctl skriver därför
`**/arkiv/** -text` i `.gitattributes`.

## 3. Struktur

Manifestet är ett Markdown-dokument som kan läsas av människor. Det innehåller
exakt ett metadatablock och exakt en filförteckning, båda som inhägnade
kodblock. All text utanför de två blocken är till för människor och SKA
ignoreras av program. Den kan vara på vilket språk som helst.

Exempel:

````markdown
# Arkivmanifest

Undertecknad intygar härmed att nedanstående filer
utgör det formellt justerade och godkända dokumentet.

## Metadata

```docctl-manifest
format: docctl-manifest
format-version: 1
sealed-at: 2026-12-01T14:03:00+01:00
generator: docctl v1.0.0
signer-fingerprint: B45B67818018218AC5A689EAA15BE32DEB2C51A0
organization-id: MIFF
organization: Miljöföreningen
organization-number: 802000-1234
```

## Arkivinnehåll (SHA-256)

```sha256sums
02b125fa12a57159617625f13fbca41ffe746ba9032a01410e540f7a11f98730  PUBLIC_KEY.asc
3e23e8160039594a33894f6564e1b1348bbd7a0088d42c4acb73eeaed59c009d  bilagor/budget 2025.pdf
ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb  protokoll.pdf
```
````

### Hitta blocken

Ett block börjar med en rad som exakt är öppningsmarkören och slutar vid
närmast följande rad som exakt är ` ``` `. Raderna däremellan är blockets
innehåll.

| Block | Öppningsmarkör |
|---|---|
| Metadata | ` ```docctl-manifest ` |
| Filförteckning | ` ```sha256sums ` |

Varje öppningsmarkör MÅSTE förekomma exakt en gång. Ett manifest där ett
block saknas, förekommer flera gånger eller inte avslutas är ogiltigt.

## 4. Innehåll

### 4.1 Metadata

Varje rad i metadatablocket har formen `nyckel: värde` (kolon och ett
mellanslag). Nyckeln består av gemener `a–z`, siffror och bindestreck och
börjar med en bokstav eller siffra (`^[a-z0-9][a-z0-9-]*$`). Värdet är resten
av raden och kan inte innehålla radbrytningar. En nyckel FÅR INTE förekomma
flera gånger.

| Nyckel | Krävs | Innehåll |
|---|---|---|
| `format` | Ja | Alltid `docctl-manifest` |
| `format-version` | Ja | Heltal, för närvarande `1` |
| `sealed-at` | Ja | Förseglingstid enligt RFC 3339 / ISO 8601 med tidszon, t.ex. `2026-12-01T14:03:00+01:00` eller `2026-12-01T13:03:00Z` |
| `signer-fingerprint` | Ja | Signeringsnyckelns (primärnyckelns) fullständiga fingeravtryck, hex med versaler |
| `generator` | Nej | Programmet som skrev manifestet, t.ex. `docctl v1.0.0` |
| `organization-id` | Nej | Föreningens kortnamn i docctl |
| `organization` | Nej | Föreningens namn |
| `organization-number` | Nej | Organisationsnummer |

Program SKA ignorera nycklar de inte känner till. Nya valfria nycklar kan
alltså läggas till utan att formatversionen ändras.

Tabellen gäller formatversion 1. Formatversion 2 beskrivs i avsnitt 9.

`sealed-at` och `signer-fingerprint` är påståenden från den som förseglade.
Det är signaturen (avsnitt 5) som bevisar vem som signerade, och en
verifierare MÅSTE kontrollera att `signer-fingerprint` stämmer med nyckeln som
signaturen faktiskt verifieras med.

### 4.2 Filförteckning

Filförteckningen använder samma format som GNU `sha256sum` (textläge, utan
escape-tecken). Varje rad är

```
<sha256>  <sökväg>
```

- `<sha256>` är filens SHA-256 som 64 hexadecimala tecken med gemener.
- Därefter följer exakt två mellanslag.
- `<sökväg>` är filens sökväg relativt arkivets rot.

Sökvägar MÅSTE uppfylla följande:

- `/` är separator, oavsett operativsystem.
- Sökvägen är relativ och har inga tomma segment, `.` eller `..`.
- Sökvägen är normaliserad till Unicode NFC.
- Sökvägen innehåller inga kontrolltecken (U+0000–U+001F, U+007F), alltså
  inga radbrytningar, och inget omvänt snedstreck (`\`).

Filer vars namn inte uppfyller kraven kan inte förseglas. Raderna MÅSTE vara
sorterade bytevis på sökvägen (UTF-8) och varje sökväg får bara förekomma en
gång.

Filförteckningen MÅSTE innehålla `PUBLIC_KEY.asc` och varje fil i arkivet,
utom:

- `ATTESTATION.md`, `ATTESTATION.md.sig` och `ATTESTATION.md.sig.ots` i roten
- systemfiler som operativsystemet skapar: `.DS_Store`, `Thumbs.db`,
  `desktop.ini` och filer vars namn börjar med `._`

Arkivet FÅR INTE innehålla symboliska länkar eller andra specialfiler.

En verifierare BÖR rapportera filer som finns i arkivet men saknas i
förteckningen, och tvärtom.

## 5. Signatur

`ATTESTATION.md.sig` är en avskild OpenPGP-signatur (RFC 4880 / RFC 9580),
ASCII-armerad, över de exakta bytesen i `ATTESTATION.md`.

- Filen MÅSTE innehålla exakt ett signaturpaket. En verifierare MÅSTE
  underkänna filer med flera paket, eftersom det annars är oklart vilken
  signatur och vilken tid som gäller.
- Signaturtypen är `0x00` (binärt dokument). Inga radslut normaliseras.
- docctl använder SHA-256 som hashalgoritm. En verifierare MÅSTE underkänna
  signaturer med MD5, SHA-1, RIPEMD-160 och SHA-224. docctl godtar SHA-256,
  SHA-384, SHA-512, SHA3-256 och SHA3-512.
- Nyckeln MÅSTE vara EdDSA (Ed25519, Ed448), ECDSA eller RSA med minst
  2048 bitar. DSA, ElGamal och mindre RSA-nycklar underkänns. Det gäller
  både primärnyckeln och en eventuell signeringsundernyckel.
- Signaturen kan vara gjord med primärnyckeln eller en signeringsundernyckel.
  `signer-fingerprint` anger alltid primärnyckelns fingeravtryck.

Signaturen kan kontrolleras med standardverktyg:

```bash
gpg --verify ATTESTATION.md.sig ATTESTATION.md
```

## 6. Publik nyckel och förtroende

`PUBLIC_KEY.asc` är signerarens publika nyckel, ASCII-armerad. Den följer med
för att arkivet ska kunna verifieras utan nätverksåtkomst och ingår i
filförteckningen.

Att signaturen stämmer mot den medföljande nyckeln bevisar **inte** vem som
har signerat. Den som har ändrat arkivet kan också ha bytt nyckel. Nyckelns
fullständiga fingeravtryck MÅSTE jämföras med en betrodd källa, till exempel
nyckelkontraktet eller föreningens nyckelkatalog.

Nyckelns giltighet (utgångsdatum och återkallelse) SKA bedömas vid
signaturens skapandetid, inte vid verifieringstillfället.

Återkallelser av primärnyckeln eller signeringsundernyckeln bedöms enligt
RFC 9580 avsnitt 5.2.3.31:

- **Mjuka** återkallelser har skälet `key superseded` (1) eller `key retired`
  (3). De gäller från sin skapandetid. Signaturer skapade före återkallelsen
  är giltiga.
- **Hårda** återkallelser är alla andra: `key compromised` (2), `no reason`
  (0), okända skäl och återkallelser utan skäl. De gör alla nyckelns
  signaturer ogiltiga oavsett tidpunkt.

Signaturens skapandetid är signerarens eget påstående. Den som har stulit
en nyckel kan därför datera en signatur till före en mjuk återkallelse. En
verifierare BÖR varna när en nyckel har återkallats mjukt efter
signaturens angivna tid, om inte ett tidsbevis (avsnitt 7) visar att
signaturen fanns före återkallelsen.

## 7. Tidsstämpel

`ATTESTATION.md.sig.ots` är ett valfritt [OpenTimestamps](https://opentimestamps.org)-bevis
över `ATTESTATION.md.sig`. Det visar att signaturen fanns vid en viss tidpunkt,
oberoende av klockan hos den som förseglade:

```bash
ots verify ATTESTATION.md.sig.ots
```

## 8. Verifiering

### Med docctl

```bash
docctl verify arkiv/ --fingerprint <betrott fingeravtryck>
docctl verify Arkivpaket.zip --keyring betrodda-nycklar.asc
```

`docctl verify` (och `seal.Verify` i Go) gör följande:

1. Läser `ATTESTATION.md` och `ATTESTATION.md.sig`. Saknas någon av dem
   avbryts verifieringen.
2. Kontrollerar signaturen mot de betrodda nycklarna (`--keyring`) eller, om
   inga anges, mot arkivets `PUBLIC_KEY.asc`. Nyckelns giltighet bedöms vid
   signaturens skapandetid (avsnitt 6).
3. Jämför signerarens fullständiga fingeravtryck med `--fingerprint`. Anges
   varken `--fingerprint` eller `--keyring` kan signerarens identitet inte
   fastställas (se nedan).
4. Kontrollerar att `signer-fingerprint` i manifestet är signerarens.
5. Kontrollerar varje fils SHA-256 och rapporterar ändrade och saknade filer
   samt filer som saknas i förteckningen.
6. Kontrollerar `ATTESTATION.md.sig.ots` med `ots verify` om programmet
   finns. Resultatet visas men påverkar inte om arkivet godkänns, eftersom
   `ots` ofta behöver en Bitcoin-nod eller väntar på bekräftelse.

Ett ZIP-arkiv verifieras utan att packas upp. Poster med osäkra namn (`..`,
absoluta sökvägar, `\`) underkänner arkivet. Innan något packas upp
kontrolleras ZIP-katalogen mot säkerhetsgränser (`seal.DefaultZIPLimits`:
högst 10 000 poster, 8 GiB okomprimerat och 200 gångers komprimering för
poster över 1 MiB), så att en zip-bomb inte kan få verifieringen att arbeta
länge. Överskrids en gräns verifieras arkivet inte alls.

#### Resultat med tre utfall

Varje kontroll ger ett av tre utfall: **godkänd**, **underkänd** eller **kan
inte fastställas**. Det sista betyder att inget fel har hittats men att
underlaget inte räcker för att avgöra kontrollen. En annan implementation
bör skilja på samma sätt.

| Kontroll | Underkänd om | Kan inte fastställas om |
|---|---|---|
| Dokumentintegritet | En fil är ändrad, saknas eller står inte i förteckningen, eller manifestet kan inte tolkas | – |
| Signatur | En signatur är ogiltig eller gjord med en annan nyckel än manifestet anger | Ingen giltig signatur finns att kontrollera |
| Nyckelns giltighet | Nyckeln var utgången vid signeringen, är hårt återkallad eller använder en svag algoritm | Nyckeln har återkallats mjukt efter signeringen (tiden kan då bara bekräftas med ett tidsbevis), eller signaturen kunde inte kontrolleras |
| Signerarens identitet | Signeraren matchar inget av de angivna betrodda fingeravtrycken | Inget betrott fingeravtryck eller betrodd nyckel angavs |
| Alla har signerat (bara version 2) | – | Någon i signerarlistan har inte signerat |
| Tidsbevis | – | Beviset saknas, är inte kontrollerat eller kunde inte verifieras (`ots` skiljer inte på ett ogiltigt bevis och ett som väntar på bekräftelse) |

Sammanfattningen är **underkänd** om någon kontroll är underkänd, **godkänd**
om alla kontroller utom tidsbeviset är godkända, och annars **kan inte
fastställas**.

`docctl verify` ger exit-kod 1 när arkivet är ändrat, en signatur eller
nyckel är ogiltig eller någon inte har signerat. Med `--strict` ger den
exit-kod 1 för allt som inte är godkänt, även när signeraren inte är
kontrollerad mot en betrodd källa.

### Manuellt

Med en betrodd nyckel i gpg:s nyckelring:

```bash
cd arkiv/
gpg --verify ATTESTATION.md.sig ATTESTATION.md
awk '/^```$/{f=0} f; /^```sha256sums$/{f=1}' ATTESTATION.md | sha256sum --strict -c -
```

`awk`-kommandot plockar ut filförteckningen. På macOS används
`shasum -a 256 -c -` i stället för `sha256sum -c -`. Kontrollera även att
arkivet inte innehåller filer som saknas i förteckningen.

Filnamn i förteckningen är i NFC. På filsystem som lagrar namn i en annan
normalform kan `sha256sum` rapportera att en fil saknas trots att den finns.

## 9. Flera signerare (version 2)

I formatversion 2 signerar flera personer samma manifest, var och en med sin
egen nyckel. Manifestet skapas en gång ("förbereds") med listan över
signerare, och varje signerare lägger sedan till en egen avskild signatur.
Arkivet är komplett när alla i listan har signerat.

### 9.1 Filer

| Fil | Innehåll | I filförteckningen |
|---|---|---|
| `ATTESTATION.md` | Manifestet | Nej |
| `keys/<FP>.asc` | Signerarens publika nyckel, ASCII-armerad, en per signerare | Ja |
| `signatures/<FP>.sig` | Signerarens avskilda signatur över `ATTESTATION.md` | Nej |
| `signatures/<FP>.sig.ots` | Valfritt OpenTimestamps-bevis över signaturen | Nej |

`<FP>` är signerarens fullständiga fingeravtryck (primärnyckeln), hex med
versaler. `ATTESTATION.md.sig`, `ATTESTATION.md.sig.ots` och `PUBLIC_KEY.asc`
finns inte i version 2. Mapparna `keys/` och `signatures/` är reserverade
bara i arkivets rot.

### 9.2 Manifest

Manifestet har samma kodning och struktur som i version 1 (avsnitt 2–3), med
tre skillnader:

1. Metadatablocket har `format-version: 2` och `prepared-at` (tiden då
   manifestet skapades, RFC 3339 med tidszon) i stället för `sealed-at`. Det
   FÅR INTE innehålla `signer-fingerprint`.
2. Det finns ett tredje block, signerarlistan, som börjar med
   ` ```docctl-signers ` och MÅSTE förekomma exakt en gång.
3. Filförteckningen MÅSTE innehålla `keys/<FP>.asc` för varje signerare och
   alla filer i arkivet utom `ATTESTATION.md`, `signatures/` i roten och
   systemfiler (avsnitt 4.2).

Varje rad i signerarlistan är

```
<fingeravtryck>  <roll>  <namn>
```

- `<fingeravtryck>` är 40 (v4) eller 64 (v6) hexadecimala tecken med versaler.
- Fälten skiljs åt av exakt två mellanslag.
- `<roll>` och `<namn>` är inte tomma och innehåller inga kontrolltecken och
  inga upprepade mellanslag.
- Samma fingeravtryck FÅR INTE förekomma flera gånger.
- Ordningen är den ordning signerarna angavs, t.ex. ordförande, sekreterare
  och justerare.

Exempel (hasharna är förkortade):

````markdown
# Arkivmanifest

Undertecknade intygar härmed att nedanstående filer
utgör det formellt justerade och godkända dokumentet.

## Metadata

```docctl-manifest
format: docctl-manifest
format-version: 2
prepared-at: 2026-12-03T18:30:00+01:00
generator: docctl v1.1.0
organization: Miljöföreningen
```

## Signerare

```docctl-signers
B45B67818018218AC5A689EAA15BE32DEB2C51A0  Mötesordförande  Anna Andersson
4D11D7223B112B41130FBB1694B3E5B76A19EA4A  Justerare  Bertil Berg
```

## Arkivinnehåll (SHA-256)

```sha256sums
6f1c…  keys/4D11D7223B112B41130FBB1694B3E5B76A19EA4A.asc
02b1…  keys/B45B67818018218AC5A689EAA15BE32DEB2C51A0.asc
ca97…  protokoll.pdf
```
````

### 9.3 Signaturer

Varje `signatures/<FP>.sig` är en avskild, ASCII-armerad OpenPGP-signatur
över de exakta bytesen i `ATTESTATION.md`, med samma krav som i avsnitt 5.
Signaturen MÅSTE vara gjord med nyckeln `<FP>`. En signerare BÖR kontrollera
att arkivets filer stämmer med manifestet innan den signerar.

Eftersom alla signerar samma manifest kan signaturerna läggas till i valfri
ordning och oberoende av varandra, t.ex. av olika personer som var och en
lägger till sin fil i git.

### 9.4 Verifiering

En verifierare MÅSTE för varje signerare i listan:

1. kontrollera att `signatures/<FP>.sig` finns och är en giltig signatur över
   `ATTESTATION.md`, gjord med nyckeln `<FP>`. Nyckelns giltighet bedöms vid
   signaturens skapandetid (avsnitt 6).
2. jämföra `<FP>` med en betrodd källa, till exempel nyckelkontraktet.
   Arkivets egna `keys/<FP>.asc` bevisar inte vem som har signerat.

Arkivet är giltigt bara om **alla** signerare har giltiga signaturer och
filförteckningen stämmer. Filer i `signatures/` från nycklar som inte står i
listan räknas som filer utanför förteckningen.

Med docctl:

```bash
docctl verify arkiv/ --fingerprint <FP1> --fingerprint <FP2> --fingerprint <FP3>
docctl verify arkiv/ --keyring styrelsens-nycklar.asc
```

Manuellt:

```bash
cd arkiv/
for k in keys/*.asc; do gpg --import "$k"; done   # eller betrodda nycklar
for s in signatures/*.sig; do gpg --verify "$s" ATTESTATION.md; done
awk '/^```$/{f=0} f; /^```sha256sums$/{f=1}' ATTESTATION.md | sha256sum --strict -c -
```

Kontrollera även att det finns en signatur för varje rad i signerarlistan
och att fingeravtrycken är de förväntade.

## 10. Äldre format (version 0)

Arkiv som förseglades innan formatversion 1 infördes saknar metadatablock.
Filförteckningen består då av rader på formen

```
- `<sökväg>` (SHA-256: `<sha256>`)
```

och förseglingstiden saknar tidszon. Signatur och publik nyckel är desamma som
i version 1. `docctl verify` kan verifiera sådana arkiv och varnar för att
formatet är äldre.

## 11. Versionshantering

`format-version` räknas upp när formatet ändras på ett sätt som äldre program
inte kan hantera. Ett program FÅR INTE försöka tolka ett manifest med en
version det inte känner till. Nya valfria metadatanycklar ändrar inte
versionen.
