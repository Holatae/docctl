# 8. Lokal signering: alternativ och rekommendation

## 8.1 Krav

1. Personliga privata nycklar lämnar aldrig personens kontroll.
2. Undertecknaren ska själv kunna kontrollera att det som signeras är det
   som visas (WYSIWYS: "what you see is what you sign").
3. Det ska gå att signera offline, med vanliga verktyg.
4. Det ska gå att införa i ett senare skede utan att resten av systemet
   ändras.

## 8.2 Alternativ A: befintlig GnuPG

| För | Emot |
|---|---|
| Hårdvarunycklar (YubiKey, OpenPGP-kort) och Kleopatra fungerar direkt via gpg-agent | gpg måste installeras och konfigureras, vilket är svårt för många föreningsmedlemmar |
| Beprövat, och nycklarna finns redan hos tekniska användare | Det är svårt att läsa utdata och fel på ett robust sätt. Versionerna skiljer sig mellan plattformar |
| Redan implementerat (`GPGSigner`, `pkg/seal/signer.go:85`) | gpg:s egna nyckellistor och tillitsmodell blandas ihop med docctl:s |

## 8.3 Alternativ B: applikationsspecifik nyckelhantering

| För | Emot |
|---|---|
| Ett program och ett flöde, och docctl kontrollerar hela upplevelsen | Docctl ansvarar för att lagringen är säker (lösenfras, Argon2, filrättigheter) |
| Klienten kan själv verifiera hashar och visa attesteringstexten innan den signerar | Inget stöd för hårdvarunycklar utan gpg eller PKCS#11-arbete |
| Finns i grunden redan (`internal/keys`) | |

*Är egen nyckelhantering säkrare?* Nej, inte i sig. En krypterad fil på disk
är lika säker som en gpg-nyckelfil med samma S2K. Den verkliga skillnaden
är hårdvara, och den nås bäst via gpg. Fördelen med B är användbarheten och
att verifieringen före signering kan byggas in.

*Operativsystemets nyckellager* (Keychain, Windows CNG/DPAPI, Secret
Service) kan inte utföra Ed25519-signaturer i OpenPGP-format. De skulle
bara kunna lagra lösenfrasen, och det försvagar snarare än stärker
skyddet. *Secure Enclave och TPM* stöder P-256 men inte Ed25519, och skulle
kräva ett annat signaturformat. Det avråds.

## 8.4 Alternativ C: signering i webbläsaren

| För | Emot |
|---|---|
| Ingen installation | **Servern levererar koden** som hanterar nyckeln eller signeringsoperationen. En komprometterad server kan leverera kod som läcker nyckeln eller signerar något annat än det som visas. Det upphäver hela poängen med att servern inte ska kunna skapa underskrifter |
| | Nyckellagring i webbläsaren (IndexedDB) är sårbar för XSS och för kodbyte |
| | Subresource Integrity skyddar inte mot en server som byter ut själva sidan |
| | WebAuthn/passkeys ger inga OpenPGP-signaturer över godtyckliga data |

**Avråds för personliga underskrifter.** Det kan accepteras för
*mottagningsbekräftelser* med låg bevisnivå, där en organisationsstämpel
("konto X bekräftade mottagning vid tid T") räcker. Det kräver då ingen
personlig nyckel alls.

### WebAssembly ändrar inte problemet

Om `pkg/seal` kompileras till WebAssembly återanvänds kryptokoden, vilket
är bra. Men en WASM-modul som laddas från organisationens server är
precis lika beroende av servern som JavaScript. Servern kan leverera en
annan modul. Problemet ligger i **vem som levererar koden**, inte i vilket
språk den är skriven i.

## 8.4b Webbläsartillägg (avfärdat)

Ett eget tillägg skulle lösa problemet att servern levererar koden.
Befintliga OpenPGP-tillägg (som Mailvelope) är byggda för e-post och kan
inte skapa avskilda signaturer över docctl:s attesteringar. Ett eget
tillägg kräver ett separat distributionsspår i flera butiker, en egen
leveranskedja och nyckellagring i webbläsarprofilen. **Beslut: det byggs
inte** (12, B20). Behovet av att signera utan installation kan i stället
mötas av andra signaturmetoder, till exempel BankID, som formatet lämnas
öppet för (05 §5.2.1).

## 8.5 Rekommendation

**B som standard, A som tillval, i samma binär.** `docctl` är klienten:

- `docctl ui` visar *Att göra* med ärenden från anslutna servrar.
- `docctl sign <server-ärende-URL | underlag.zip>` gör samma sak i
  terminalen.
- Signeraren väljs bland docctl-nycklar och gpg-nycklar (`--gpg-key`).

Inget separat program behöver underhållas, och logiken för verifiering
och signering är exakt densamma som i CLI:t.

### Kommunikation mellan webbapplikation och klient

**Rekommendation: klienten arbetar direkt mot serverns API, inte via
webbläsaren.**

1. **Parkoppling, en gång per dator och server** (likt OAuth 2.0 device
   flow):
   - I `docctl ui` → *Anslut server* anger man server-URL:en. Klienten
     visar en kod med 8 tecken.
   - Användaren loggar in på webben och anger koden under *Inställningar →
     Enheter*.
   - Servern ger klienten en enhetstoken med begränsad räckvidd: läsa
     tilldelade ärenden, hämta deras filer och ladda upp signaturer. Den
     går att återkalla per enhet.
2. **Signering:**
   - Klienten hämtar ärendet, `ATTESTATION.md`, `MANIFEST.md` och filerna.
   - Den hashar själv alla filer och kontrollerar dem mot `MANIFEST.md`.
     Den kontrollerar `manifest-sha256` i attesteringen och att den egna
     nyckelns fingeravtryck står i signerarlistan.
   - Den visar attesteringstexten exakt som den står i filen, och filerna
     öppnas i användarens lokala visningsprogram.
   - Användaren godkänner och anger lösenfras. Klienten signerar och
     verifierar sin egen signatur (som `Sign` gör i dag) och laddar upp den.
   - Servern verifierar signaturen med samma `pkg/seal`-funktion, skapar en
     OTS-stämpel och uppdaterar ärendet.
3. **Knappen i webben** visar *Öppna i docctl* med en länk av typen
   `docctl://ärende/<server>/<id>`. Den är valfri och kräver att
   operativsystemet har en hanterare registrerad. Utan registrerad
   hanterare visas instruktionen "öppna docctl → Att göra" och
   kommandoraden `docctl sign <URL>` att kopiera.

**Varför ingen localhost-brygga** (där webbsidan anropar
`http://127.0.0.1:<port>`): Det kräver CORS-undantag i den lokala servern
för serverns origin. Varje webbsida kan då försöka nå den lokala
signeringstjänsten. Chrome begränsar också allt mer anrop från publika
sidor till lokala adresser (Private Network Access). Dessutom skulle
servern kunna styra vad klienten gör. Med parkoppling hämtar klienten
själv och visar själv.

### Offline och manuellt

- Webben: *Exportera signeringsunderlag* ger en ZIP med `ATTESTATION.md`,
  `MANIFEST.md`, filerna och en `LÄS_MIG.txt` med kommandon.
- Signering med `docctl sign underlag.zip` (som ger `<FP>.sig`) eller med
  `gpg --armor --detach-sign --digest-algo SHA256 ATTESTATION.md`.
- Webben: *Importera signatur*. Servern verifierar och kopplar signaturen
  till rätt signerare via fingeravtrycket.

## 8.6 Konsekvens för etapperna

- Etapp 2 (`docctl ui`) bygger det lokala nyckelförrådet och signering av
  lokala arkiv.
- Etapp 3 (`docctl serve`) har offline-export och import från start. Det
  räcker för att servern ska vara användbar.
- Parkopplingen och *Att göra* från servern i klienten kan komma sist i
  etapp 3 eller som en egen liten etapp. Servern behöver bara tre
  endpoints för det: device-kod, lista ärenden och ladda upp signatur.
