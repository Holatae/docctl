# 5. Kryptografisk design och tillitsmodell

Det här avsnittet täcker punkterna 6–8 och 10–12 i beställningen:
grundmodell, organisationens identitet, personliga nycklar, flera
attesteringar, OpenTimestamps och oberoende verifiering.

## 5.1 Bedömning av den befintliga implementationen

### Det som är bra

| Område | Bedömning |
|---|---|
| Signaturtyp | Avskild, binär (0x00) signatur över exakta bytes. Inga problem med radslutsnormalisering. Kompatibel med gpg (`pkg/seal/interop_test.go`) |
| Algoritm | Ed25519 (v4 EdDSA) via go-crypto. Modernt, snabbt, deterministiskt och fungerar med GnuPG ≥ 2.1 |
| Hash | SHA-256 för filer och som standard i signaturen (`signer.go:64` använder `nil`-konfiguration, vars standard är SHA-256. `GPGSigner` anger `--digest-algo SHA256`) |
| Fingeravtryck | Bara fullständiga, 40 eller 64 tecken (`verify.go:139`) |
| Historisk giltighet | Signaturen verifieras med `packet.Config.Time` satt till signaturens skapandetid (`verify.go:424`, `multi.go:571`) |
| Medföljande nyckel | Betraktas inte som betrodd. Utan `--fingerprint`/`--keyring` varnar verifieringen |
| Undernycklar | `VerifyDetachedSignature` hittar rätt signeringsundernyckel och kontrollerar dess bindningssignatur. Manifestet anger alltid primärnyckelns fingeravtryck |
| Filhantering | Symlänkar, specialfiler, NFC-dubbletter och osäkra ZIP-namn avvisas |

### Brister, i prioritetsordning

**K1 – Privatnyckeln skyddas svagt (hög).**
`GenerateKey` krypterar med `PrivateKey.Encrypt(pin)` (`keys.go:132`). I
go-crypto v1.4.1 innebär det Iterated+Salted S2K med SHA-256 och
count 65 536, AES-256 i CFB och checksumma i stället för AEAD. Minsta
längd är 6 tecken (`keys.go:40`). En läckt nyckelfil med en PIN på sex
siffror knäcks på sekunder. *Åtgärd:*
- `EncryptWithConfig` med Argon2 S2K (RFC 9580) och AEAD
- lösenfras i stället för PIN, med minst 12 tecken eller fyra slumpade ord
  som förslag
- befintliga nycklar krypteras om vid nästa upplåsning, efter fråga
- GnuPG < 2.5 kan inte läsa Argon2-skyddade nycklar. Export till gpg sker
  därför via ett separat kommando som krypterar om med gpg-kompatibel
  S2K och varnar

**K2 – Återkallelser tolkas mjukare än RFC 9580 föreskriver (hög).**
go-crypto behandlar bara skälet `KeyCompromised` som hårt, alltså giltigt
bakåt i tiden. Alla andra återkallelser, även de *utan skäl* och med
`NoReason`, gäller först från sin skapandetid. RFC 9580 §5.2.3.31 anger
att bara *superseded*, *retired* och *user ID no longer valid* är mjuka.
Saknat skäl och `NoReason` ska alltså vara hårda. docctl förgenererar
sitt återkallningscertifikat med `packet.NoReason` (`keys.go:97`), och det
blir därmed mjukt vid docctl:s egen verifiering.

*Konsekvens:* Den som har stulit en nyckel kan skapa en signatur med en
skapandetid *före* återkallelsen (signaturtiden är bara ett påstående),
och den godkänns.

*Åtgärd:*
1. En egen revokationspolicy i `pkg/seal`, ovanpå go-crypto: alla
   återkallelser av primärnyckeln eller undernyckeln vars skäl inte är
   superseded eller retired räknas som hårda.
2. Det förgenererade certifikatet skapas med `KeyCompromised`, eftersom
   det i praktiken används vid förlust eller stöld. Vid planerad
   avveckling skapar användaren ett nytt certifikat med skälet *retired*.
   Det kräver den privata nyckeln.
3. För mjukt återkallade nycklar godkänns en signatur bara om ett OTS-bevis
   visar att den fanns före återkallelsen. Annars blir resultatet *kan inte
   fastställas* (se §5.7).

**K3 – Privata nycklar ligger i arbetsytan (medel).**
`.keys/` ligger i projektroten (`keys.go:47`). Den står i `.gitignore`,
men arbetsytor synkas ofta med molntjänster eller delade diskar. *Åtgärd:*
flytta till `os.UserConfigDir()/docctl/keys/` med rättigheterna `0700`.
Vid första körning flyttas befintliga nycklar efter fråga.

**K4 – Verifieringen har bara två utfall (medel).**
`Report.OK()` (`verify.go:122`) är sant även när signeraren inte är
betrodd. Problemet syns bara i `Warnings`. I ett grafiskt gränssnitt leder
det lätt till en grön bock som saknar grund. *Åtgärd:* ett nytt resultat
med separata kontroller och tre utfall (§5.7). `OK()` behålls för
CLI-kompatibilitet.

**K5 – OTS kräver Python-klienten och påverkar inte resultatet (medel).**
`checkOTS` (`verify.go:693`) kör `ots verify`. Om programmet saknas blir
statusen "inte kontrollerad". `ots verify` kräver dessutom en lokal
Bitcoin-nod eller använder öppna block explorers. *Åtgärd:* se §5.6.

**K6 – Personuppgifter i nycklarna (medel).**
`GenerateKey` lägger namn, etikett och e-post i användar-ID:t. Den publika
nyckeln kopieras in i varje arkiv (`PUBLIC_KEY.asc`, `keys/<FP>.asc`) och
kan aldrig raderas därifrån. *Åtgärd:* bara namn som standard, och e-post
som tillval. Utred tillsammans med registret (§5.5).

**K7 – Mindre saker (låg).**
- `openpgp.NewEntity` skapar en krypteringsundernyckel som aldrig används.
  Den gör ingen skada, men den gör nyckeln större och ger användaren en
  falsk förväntan om kryptering. Den kan tas bort när nyckeln skapas.
- Verifieraren bör uttryckligen avvisa SHA-1, MD5 och RIPEMD-160 i
  signaturer och nyckelbindningar. Sätt det i `packet.Config` i stället för
  att lita på bibliotekets standard, och testa det.
- `VerifyZIP` begränsar storleken på manifest och signatur (`maxSealFileSize`)
  men inte den totala uppackade storleken eller antalet poster. Det är
  ofarligt för hashning eftersom den strömmar, men det bör finnas gränser
  vid uppladdning till servern (antal poster, total storlek,
  komprimeringsgrad).
- `readSignaturePacket` läser bara det första paketet. En `.sig` med flera
  signaturer ska avvisas uttryckligen. Det gör spec och kod entydiga.
- `Seal`/`Prepare` med `Force` tar bort befintliga signaturer. Det är
  rimligt lokalt men ska aldrig vara möjligt i serverläge, där låsta
  versioner är oföränderliga.
- `--pin` på kommandoraden (`main.go:288`) bör tas bort helt i nästa
  större version.

### Algoritmer

| Fråga | Rekommendation |
|---|---|
| Ed25519 eller RSA | Generera bara Ed25519. Verifiera RSA ≥ 2048 bitar, eftersom gpg-användare och hårdvarunycklar ofta har RSA. Avvisa RSA < 2048 och DSA |
| v4 eller v6 (RFC 9580) | Stanna på v4 tills vidare. GnuPG 2.4 stöder inte v6, och GnuPG och RFC 9580 (LibrePGP-frågan) har gått olika vägar. Formatet tillåter redan fingeravtryck med 64 tecken, och verifieringen ska klara v6 så fort go-crypto gör det |
| Hash | SHA-256 räcker för överskådlig tid. Manifestet anger blocket som `sha256sums`, och en framtida algoritm blir ett nytt block (`sha512sums`) i en ny formatversion. Inget mer behöver förberedas |
| Postkvant | Följ IETF:s arbete med kompositsignaturer (ML-DSA + Ed25519) och stödet i go-crypto v2. Det viktigaste skyddet för befintliga arkiv är OTS plus förnyad attestering (§5.6.4). Kvantdatorer hotar framtida förfalskningar, inte signaturer som redan är tidsförankrade |

## 5.2 Formatversion 3: manifest skilt från attesteringar

### Problemet

I v1 är manifestet och intygandet samma fil, med en signerare. I v2 är det
också samma fil, men med en signerarlista som låses när arkivet förbereds.
I ingen av dem kan en ny attestering läggas till i efterhand, till exempel
en arkivattestering flera år senare, utan att manifestet ändras.

### Förslag

```
paket/
├── MANIFEST.md                       versionens filer och hashar (inte signerat för sig)
├── dokument.pdf
├── bilagor/…
├── keys/<FP>.asc                     publika nycklar för alla signerare (utanför MANIFEST)
├── org/                              organisationens bevis (utanför MANIFEST)
│   ├── ORG_KEY.asc
│   ├── bekräftelser/<FP>.md + .sig   nyckelbekräftelser
│   ├── befattningar/<id>.md + .sig   befattningsintyg
│   └── policy/<sha256>.md + .sig     signeringspolicy
└── attesteringar/
    ├── 2026-05-05-justering/
    │   ├── ATTESTATION.md            typ, text, manifest-sha256, signerare, policy-sha256
    │   └── signaturer/openpgp-<FP>.sig (+ .sig.ots)
    └── 2031-02-10-arkiv/
        ├── ATTESTATION.md            hänvisar även till tidigare attesteringars sha256
        └── signaturer/openpgp-<FP>.sig (+ .sig.ots)
```

**`MANIFEST.md`** har samma uppbyggnad som i dag (metadata och `sha256sums`)
men utan signeraruppgifter. Det är dokumentversionens identitet:
`manifest-sha256` = SHA-256 av filens exakta bytes.

**`ATTESTATION.md`** (en per attestering) innehåller:

````markdown
# Justering av protokoll

Undertecknade intygar att protokollet i nedanstående version
är justerat och överensstämmer med vad som beslutades.

```docctl-attestation
format: docctl-attestation
format-version: 3
attestation-type: justering
created-at: 2026-05-05T19:30:00+02:00
manifest-sha256: 9f2c…
policy-sha256: 41ab…                       (valfri)
supersedes-or-follows: 77de…               (valfri, sha256 av tidigare ATTESTATION.md)
organization-fingerprint: ABCD…            (valfri)
```

```docctl-signers
openpgp:B45B…51A0  Mötesordförande  Anna Andersson
openpgp:4D11…EA4A  Justerare  Bertil Berg
```
````

- Signaturen ligger över `ATTESTATION.md`. Den binder texten, typen,
  manifestets hash och därmed transitivt varje fils hash.
- Signerarlistan anger vilka som *förväntas* signera. Kravet på att alla
  måste signera kontrolleras som i v2.
- Varje signerare anges som `<metod>:<identifierare>`. I v3 finns bara
  metoden `openpgp`, och identifieraren är det fullständiga
  fingeravtrycket. Prefixet gör att andra signaturmetoder kan läggas till
  senare utan en ny formatversion (§5.2.1).
- `attestation-type` är en kontrollerad lista: `avtal`, `godkännande`,
  `justering`, `fastställande`, `arkivattestering`, `bestyrkande`,
  `mottagning` och `organisationsstämpel`. Okända typer visas som text men
  ändrar inte hur verifieringen görs.
- En **organisationsstämpel** är en attestering av typen
  `organisationsstämpel` som signeras med organisationens
  stämpel-undernyckel. Gränssnittet visar den aldrig som en personlig
  underskrift.

**Varför `keys/` och `org/` står utanför MANIFEST:** De kan behöva
kompletteras senare, till exempel med en nyckelbekräftelse som utfärdas
efter signeringen eller med en förnyad nyckel. Varje fil i dem är
självverifierande (signerad eller identifierad med fingeravtryck), så det
krävs ingen hash i manifestet för att upptäcka ändringar. Det som en
attestering faktiskt förlitar sig på (policyn) hashas in i den.

**Exakta bytes:** Ingen kanonisering av JSON eller XML. Signaturen gäller
filens bytes, med samma regler för kodning som i dag (UTF-8, LF, ingen CR).

### Att upptäcka borttaget material

| Borttaget | Upptäcks av |
|---|---|
| Fil i versionen | `MANIFEST.md` (som i dag) |
| Signatur i en attestering | Signerarlistan i `ATTESTATION.md` |
| OTS-bevis | Bara om verifieraren kräver OTS (policy) eller har en äldre kopia. OTS-beviset kan inte hashas in, eftersom det ändras vid uppgradering |
| Hel attestering | Inte i paketet självt. Upptäcks genom en senare attestering som hänvisar till den (`supersedes-or-follows`), genom ett **bevisindex** som organisationen stämplar vid export, eller genom organisationens transparenslogg (§5.7.3) |
| Organisationens bevis | Policyn har sin hash i attesteringen. Nyckelbekräftelser: verifieringen visar "identitet kan inte fastställas" |

Det är en grundläggande begränsning att den som bara har ett paket inte kan
veta att det fanns *fler* attesteringar. Underlaget ska inte lova mer än så.

### 5.2.1 Öppet för andra signaturmetoder (till exempel BankID)

Konstruktionen *attestering → avskild signatur över attesteringens bytes →
OTS över signaturen* förutsätter egentligen inte OpenPGP. Varje metod som
kan skriva under en godtycklig byte-sträng, eller en hash av den, passar
in. Formatet lämnas därför öppet, men bara med det minsta som krävs:

- Signerare anges som `<metod>:<id>` (ovan).
- Signaturfiler heter `signaturer/<metod>-<id>.<ändelse>`, till exempel
  `openpgp-<FP>.sig`. Tidsbeviset är alltid `<signaturfil>.ots`, eftersom
  OTS fungerar på alla bytes.
- **En verifierare som inte känner till en metod ger *Kan inte
  fastställas*, aldrig *Godkänd*.** Specen kräver det uttryckligen.
- I koden byggs **ingen** abstraktion för flera metoder förrän en andra
  metod faktiskt införs. Det som förbereds är bara formatet.

**BankID (och Freja eID) som exempel, och vad det skulle innebära:**

| Fråga | Bedömning |
|---|---|
| Teknik | BankID:s signeringsflöde skriver under en synlig text (`userVisibleData`) och dold data (`userNonVisibleData`). Attesteringens SHA-256 läggs i den dolda datan och titel plus intygandetext i den synliga. Resultatet är en XML-signatur med bankens certifikatkedja och ett OCSP-svar från signeringstillfället. Den sparas som `signaturer/bankid-<id>.xml` och stämplas med OTS som vilken signatur som helst |
| Servern kan inte förfalska | Stämmer. Nyckeln finns hos banken och användaren godkänner i BankID-appen. Principen att servern inte kan skapa en personlig underskrift håller |
| WYSIWYS | **Sämre** än med den lokala klienten. Användaren ser bara den text servern skickar och kan inte kontrollera hashen i den dolda datan. En komprometterad server kan visa titeln på dokument A men låta signera hashen för B. Det upptäcks i efterhand vid verifiering men inte när användaren signerar |
| Identitet | Kommer från banken och inte från organisationens nyckelbekräftelse. Kontrollen "verifierad identitet" blir *godkänd via BankID-utfärdare*. Det är starkare identifiering än organisationens egen, men det gör organisationen beroende av en extern identitetsleverantör, vilket principerna ville undvika. Därför bara som tillval |
| Långtidsverifiering | Kräver att certifikatkedjan och OCSP-svaret sparas i paketet, och att någon kan tolka XML-signaturen om 20 år. Det är svårare än OpenPGP, men OTS ger fortfarande tidsförankringen |
| Personuppgifter | BankID-signaturen innehåller **personnummer**, och det kan inte tas bort ur en signerad fil. Det krockar med 05 §5.5 och GDPR. Här behövs ett tydligt beslut |
| Avtal och kostnad | Kräver ett avtal som förlitande part med en bank eller en mellanhand och en löpande avgift. Det finns ett krav på organisationsnummer. Det behöver utredas |
| Krav på servern | Flödet drivs av servern (anrop till BankID:s API med klientcertifikat). Det fungerar bara i organisationsläge, inte lokalt |

Samma resonemang gäller EU:s digitala identitetsplånbok (eIDAS 2). Den
kan på sikt ge kvalificerade underskrifter via en fjärrsignaturtjänst.
Den skulle då bli ytterligare en metod med samma struktur.

## 5.3 Personliga nycklar och registrering

### Nyckelns livscykel

1. **Generering** sker lokalt (`docctl ui` eller CLI): Ed25519, användar-ID
   med bara namn, skyddad med lösenfras via Argon2, ett hårt
   återkallningscertifikat sparas separat och skrivs ut på papper med
   QR-kod.
2. **Bevis på innehav.** Klienten skapar ett *registreringsuttalande* och
   signerar det:
   ```
   docctl-key-registration
   organization-fingerprint: …
   key-fingerprint: …
   person: Anna Andersson
   purposes: personlig-underskrift
   nonce: <från servern eller slumpad>
   created-at: …
   ```
3. **Fysisk handling.** Registreringsblanketten (en utökning av
   `modul_nyckelkontrakt.typ`) innehåller personens och organisationens
   identitet, fullständigt fingeravtryck, algoritm, ändamål,
   giltighetsperiod, hänvisning till policy (med hash), skyldigheter vid
   förlust, rutin för återkallelse och **SHA-256 av det signerade
   registreringsuttalandet**. Personen och organisationens företrädare
   skriver under för hand efter kontroll av ID-handling.
   Personnummer skrivs **inte** in i några digitala filer.
4. **Nyckelbekräftelse.** Organisationen signerar offline med sin
   certifieringsnyckel ett dokument (`docctl-key-confirmation`) med
   fingeravtryck, personens namn eller pseudonymt ID, ändamål,
   giltighetsperiod, policy-hash, hash av registreringsuttalandet och
   datum för identitetskontrollen. Bekräftelsen läggs i `org/bekräftelser/`
   i varje exporterat paket där nyckeln förekommer.
5. **Återkallelse.** Personen återkallar med sitt certifikat, eller så
   *upphäver* organisationen bekräftelsen genom ett signerat
   upphävandedokument. Det andra fallet kräver inte personens nyckel och
   täcker en förlorad nyckel. Båda publiceras i registret.

### Säkerhetskopiering av personliga nycklar

- Ingen nyckeldeponering hos organisationen.
- En krypterad export (samma Argon2-skydd) till ett USB-minne eller en
  lösenordshanterare. Docctl visar en påminnelse.
- Förlorad nyckel: återkalla eller upphäv, skapa en ny nyckel och gör en ny
  registrering. Gamla signaturer **förblir giltiga**, eftersom de är
  tidsförankrade och återkallelsen är mjuk (*retired*) eller görs genom att
  bekräftelsen upphävs.
- Operativsystemets nyckellager (Keychain, DPAPI, Secret Service) är **inte**
  lämpliga för OpenPGP-nycklar, eftersom de inte kan utföra själva
  signeringen. De skulle bara kunna lagra lösenfrasen, vilket inte ger mer
  säkerhet. Hårdvarunycklar stöds via gpg (se 08).

## 5.4 Organisationens kryptografiska identitet

```
Organisationens primärnyckel  (Ed25519, bara C = certifiering; offline)
 ├─ signerar: nyckelbekräftelser, befattningsintyg, policyer, upphävanden,
 │            registerutgåvor, byte av undernyckel
 └─ undernyckel S (signering; på servern, roteras t.ex. årligen)
     └─ signerar: organisationsstämplar (arkivkvitto, mottagningskvitto,
                  "ärendet slutfört", bevisindex vid export, loggankare)
```

**Viktig OpenPGP-detalj:** Bara primärnyckeln kan certifiera andra
nycklar. Nyckelbekräftelser görs därför som **signerade dokument** och
inte som OpenPGP-certifieringar (WoT). Det är dessutom bättre, eftersom
dokumentet kan ange ändamål, period och policy, vilket en certifiering inte
kan. Senare kan en vanlig certifiering läggas till för gpg-användare.

**Var primärnyckeln förvaras:** en krypterad fil på en dator som oftast är
offline, eller på ett USB-minne i föreningens kassaskåp, eller på en
OpenPGP-hårdvarunyckel via gpg. Ceremonin är ett CLI-kommando som tar en
*begäran* från servern (en ZIP med det som ska signeras), visar varje
dokument och skriver tillbaka signaturerna:

```
docctl org sign-requests begäran.zip --key org-primär.asc   → svar.zip
```

### Manuellt eller automatiskt

| Åtgärd | Nyckel | Sätt |
|---|---|---|
| Nyckelbekräftelse, upphävande | Primär | **Manuellt** (offline-ceremoni) |
| Befattningsintyg | Primär | **Manuellt** (efter val, normalt en gång om året) |
| Signeringspolicy | Primär | **Manuellt** |
| Registerutgåva (publik lista) | Primär | **Manuellt** vid ändring. Mellan utgåvorna stämplas loggen automatiskt |
| Byte av undernyckel | Primär | **Manuellt** |
| Arkivkvitto, mottagningskvitto, "ärende slutfört" | Undernyckel S | Automatiskt |
| Bevisindex vid export | Undernyckel S | Automatiskt |
| Loggankare (huvudet i händelseloggens hashkedja) | Undernyckel S + OTS | Automatiskt, dagligen |

### Kompromettering och byte

- **Servern komprometteras:** angriparen kan skapa falska stämplar med S.
  Åtgärd: S återkallas *som röjd* med primärnyckeln. Stämplar som har ett
  OTS-bevis från före intrånget kan bedömas *manuellt*. Automatiskt
  underkänns de, eftersom en röjd nyckel underkänner allt. Därför är
  stämplar avsiktligt lågvärdiga bevis. Personliga underskrifter och
  nyckelbekräftelser påverkas inte.
- **Primärnyckeln röjs:** detta är det allvarliga fallet. Skapa en ny
  primärnyckel, låt styrelsen fatta ett beslut som protokollförs och
  signeras med personliga nycklar, publicera det nya fingeravtrycket på
  samma sätt som det gamla och gör om bekräftelser av aktiva nycklar.
  Gamla bekräftelser med OTS från före röjningen kan fortfarande bedömas
  manuellt.
- **Planerat byte:** den gamla primärnyckeln signerar den nya (korssignatur).
  Den gamla återkallas som *superseded*, och historiska bekräftelser
  förblir giltiga.

**Tillitsankaret** är organisationens primärnyckels fingeravtryck. Det ska
publiceras på flera oberoende ställen: i stadgarna eller ett
årsmötesprotokoll, på webbplatsen och i nyckelregistret. Verifieringen
anger det med `--org-fingerprint` eller via inställningar.

## 5.5 Publikt nyckelregister

| Fråga | Förslag |
|---|---|
| Innehåll | Fingeravtryck, pseudonymt person-ID, ändamål, giltig från och till, status (aktiv, upphävd, återkallad, röjd), tid för statusändring. Namn **bara med samtycke**. Ingen e-post och inget personnummer |
| Form | En utgåva är en textfil (`docctl-key-register`) signerad med primärnyckeln. Den innehåller hashen av föregående utgåva (kedja) och ett OTS-bevis. Den publiceras som statiska filer, som en webbsida eller under `/.well-known/docctl/` |
| Historik | Utgåvorna raderas inte. Spärrstatus vid en viss tid går att räkna ut i efterhand |
| GDPR | Rättslig grund behöver utredas (troligen berättigat intresse eller samtycke). Ett pseudonymt ID och avsaknaden av namn begränsar problemet. Att en rad aldrig kan raderas ur en signerad kedja måste vägas mot rätten till radering. Utred med jurist |

## 5.6 OpenTimestamps

### 5.6.1 Vad OTS bevisar

OTS bevisar att en *hash* fanns före tiden för ett visst Bitcoin-block. Det
ger en **övre gräns** för när signaturen skapades. Den undre gränsen ges
bara av signaturens eget påstående. Rapporten ska skilja på:

| Begrepp | Källa |
|---|---|
| Angiven signeringstid | Signaturpaketets `CreationTime` (ett påstående) |
| Registreringstid | När servern tog emot signaturen (`signature.mottagen_vid`, serverns påstående, i händelseloggen) |
| Påbörjad tidsförankring | `.ots` med bara kalenderattestering (väntar) |
| Slutförd tidsförankring | `.ots` med Bitcoin-attestering, kontrollerad mot ett blockhuvud: "fanns senast <blocktid>" |

### 5.6.2 Implementation

- En OTS-implementation i Go (`pkg/ots`) ersätter Python-klienten. Utvärdera
  `github.com/nbd-wtf/opentimestamps` (Unlicense, kan skapa, läsa,
  uppgradera och verifiera). Om den inte håller måttet skrivs en minimal
  egen läsare. Formatet är litet och väldokumenterat och använder bara
  SHA-256, RIPEMD-160 och append/prepend-operationer. Det är ingen ny
  kryptografisk primitiv, men det är säkerhetskritisk tolkning och ska
  testas med testvektorer från python-opentimestamps.
- **Beviset ska kontrolleras mot rätt fil:** OTS-filens startdigest ska vara
  lika med SHA-256 av signaturfilens bytes. Att en `.ots` bara finns räcker
  aldrig.
- **Blockhuvuden:** konfigurerbar källa. (a) En egen Bitcoin-nod, som är
  starkast. (b) En eller flera Esplora-tjänster. Med flera källor ska
  svaren jämföras. (c) Offline: rapporten visar block och merkle-rot så att
  vem som helst kan kontrollera det senare. Rapporten anger alltid vilken
  källa som användes.

### 5.6.3 Uppgradering och otillgängliga tjänster

- Stämpling skickas till minst två kalendrar. Om ingen svarar sparas
  signaturen ändå, och ett jobb försöker igen med ökande intervall.
  Statusen är då "tidsförankring väntar".
- Uppgradering: jobbet hämtar ett komplett bevis från kalendern, normalt
  efter några timmar, och sparar den nya `.ots` som en ny blob. Den gamla
  ersätts i paketet. Det går bra eftersom OTS-filen inte är hashad någonstans.
- Lokalt: `docctl ots upgrade <arkiv>` och automatiskt vid verifiering om
  det går att nå nätet.

### 5.6.4 Långsiktiga hot

| Hot | Hantering |
|---|---|
| Nyckeln går ut | Ingen påverkan. Giltigheten bedöms vid signeringstiden |
| Nyckeln återkallas, mjukt | Signaturer med OTS från före återkallelsen är giltiga. Utan OTS: *kan inte fastställas* |
| Nyckeln röjs (hård återkallelse) | Alla signaturer underkänns automatiskt. Signaturer med OTS från före den tidpunkt då nyckeln senast var säker kan bedömas manuellt. Rapporten visar det |
| Historisk befogenhet | Befattningsintyg med period (§5.4) jämförs med signeringstiden. Utan intyg: *befogenhet kan inte fastställas* |
| Ed25519 eller SHA-256 försvagas | **Förnyad attestering:** en arkivattestering med en ny algoritm och nytt OTS-bevis, som hashar det gamla materialet, inklusive gamla signaturer och OTS-bevis, innan den gamla algoritmen är bruten. Det är samma princip som i ETSI:s arkivtidsstämplar och RFC 4998 (ERS). Formatversion 3 stöder det via `arkivattestering`, och det behöver inte byggas förrän det behövs |

## 5.7 Oberoende verifiering

### 5.7.1 Resultatmodell

Varje kontroll ger ett av tre utfall: **Godkänd**, **Underkänd** eller
**Kan inte fastställas**, plus en motivering.

| Kontroll | Godkänd om | Underkänd om | Kan inte fastställas om |
|---|---|---|---|
| Dokumentintegritet | Alla hashar stämmer och det finns inga okända filer | Avvikelse | – |
| Kryptografisk signatur | Varje förväntad signatur verifieras | Ogiltig signatur, eller signatur med röjd nyckel | Signatur saknas och ärendet kräver den inte |
| Nyckelns giltighet | Giltig vid signeringstiden enligt §5.1 K2 | Utgången eller hårt återkallad | Mjukt återkallad utan OTS före återkallelsen |
| Verifierad identitet | Nyckelbekräftelse från betrodd organisation, eller fingeravtryck som användaren angett | Bekräftelsen är ogiltig eller upphävd före signeringen | Ingen bekräftelse eller betrodd nyckel finns |
| Tidsbevis | OTS verifierad mot blockhuvud | OTS hör inte till signaturen eller är ogiltig | Saknas, väntar eller kunde inte kontrolleras |
| Befogenhet | Befattningsintyg täcker signeringstiden | Intyget visar att befattningen inte gällde | Intyg saknas |
| Ärendets krav | Alla krav i signerarlistan är uppfyllda | – | (bara om listan inte kan tolkas) |
| Organisationens identitet | Organisationsnyckeln matchar betrott fingeravtryck | Felaktig signatur | Inget betrott fingeravtryck angivet |

Sammanfattning: **Underkänd** om något är underkänt. **Godkänd** bara om
integritet, signatur, nyckel, identitet och krav är godkända. Annars **kan
inte fastställas**. Policyn kan kräva mer, till exempel att tidsbevis och
befogenhet också ska vara godkända.

### 5.7.2 En medföljande nyckel är aldrig betrodd

Det gäller redan i dag och bibehålls. Identiteten blir godkänd bara via ett
fingeravtryck som användaren har angett, den lokala betrodda katalogen
eller en nyckelbekräftelse från en organisation vars fingeravtryck är
betrott.

### 5.7.3 Transparens mot servern

- Händelseloggen är en hashkedja (§4.2). Huvudet stämplas dagligen med
  undernyckeln S och OTS.
- Varje exporterat paket innehåller ett **bevisindex** (`org/INDEX.md` +
  `.sig`), stämplat med S. Det listar alla attesteringar och signaturer för
  versionen vid exporttiden och anger loggens huvud.
- En mottagare som senare får ett "nyare" paket med färre attesteringar
  kan alltså upptäcka det. Den som bara har ett paket kan inte det
  (se §5.2).

## 5.8 Juridiska begränsningar som behöver utredas

Underlaget gör inga juridiska påståenden. Följande behöver utredas av
någon med juridisk kompetens:

1. **eIDAS art. 26 (avancerad elektronisk underskrift):** unikt kopplad
   till undertecknaren, kan identifiera undertecknaren, skapad med medel
   under undertecknarens kontroll, och kopplad till uppgifterna så att
   ändringar upptäcks. Konstruktionen kan uppfylla kraven tekniskt.
   Identifieringen vilar dock på organisationens egen ID-kontroll och inte
   på en betrodd tjänsteleverantör. Det är *inte* en kvalificerad
   underskrift (QES) och kan inte bli det utan ett kvalificerat certifikat
   och en kvalificerad anordning.
2. **Format:** OpenPGP är inget ETSI AdES-format (PAdES, CAdES, XAdES,
   ASiC). Om mottagare kräver ett sådant format krävs en annan lösning.
   Hur detta påverkar bevisvärdet behöver utredas.
3. **Formkrav (avgränsat):** Myndigheter och vissa organisationer, till
   exempel banker, godtar bara egenhändig underskrift eller vissa
   specifika signeringstjänster. Systemet kommer aldrig att uppfylla deras
   krav, och det är **inte ett mål** (beslut, 12 J3). Sådana handlingar
   skrivs under på det sätt mottagaren kräver. En skanning eller den
   signerade filen kan sedan arkiveras i docctl med en arkivattestering.
   Det som återstår att utreda är bara vilka *interna* handlingstyper i en
   förening som har formkrav, till exempel enligt stadgarna.
4. **eIDAS 2** (förordning 2024/1183) och EU:s digitala identitetsplånbok:
   om och hur plånboken på sikt kan ersätta den fysiska
   identitetskontrollen.
5. **GDPR:** registret, namn i nycklar och arkiv som inte kan raderas.
6. **Bevisvärde i svensk rätt:** fri bevisprövning. Dokumentera rutinerna
   (policy, ID-kontroll), eftersom det är de som avgör hur mycket en
   underskrift väger.
