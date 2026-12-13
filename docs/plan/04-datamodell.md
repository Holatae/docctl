# 4. Datamodell och lagringsstrategi

## 4.1 Princip: bevis i filer, arbetsläge i databasen

Samma modell används i lokalt läge och organisationsläge (03 §3.5). I
lokalt läge är tabellerna för konton, sessioner och behörigheter tomma,
och personregistret innehåller bara användaren själv och personer vars
publika nycklar användaren litar på.

| Lagras i | Innehåll | Krav |
|---|---|---|
| **Blob-lager** (filer, innehållsadresserade) | Dokumentfiler, manifest, attesteringar, signaturer, OTS-bevis, publika nycklar, nyckelbekräftelser, policyer | Skrivs en gång och ändras aldrig. Sökvägen är `blobs/sha256/ab/cd/<hash>` |
| **SQLite** | Metadata, personer, konton, behörigheter, ärenden, status, sökindex, händelselogg, jobb | Transaktioner, främmande nycklar, `WAL` |

Varför inte bara filer, som i dag? Konton, sessioner, behörigheter, ärenden
som pågår och sökning behöver transaktioner och index. Med bara filer
skulle vi bygga en sämre databas själva.

Varför inte bara databas? Bevismaterialet ska kunna exporteras och
verifieras byte för byte utan docctl. Att lagra det som vanliga filer med
hash som namn gör det enkelt att granska, säkerhetskopiera och kontrollera
(`sha256sum`).

Varför inte PostgreSQL? Det är en extra tjänst att drifta och ger inget en
förening behöver. SQLite klarar storleken.

En egenskap att bevara: **allt bevismaterial för en version ska kunna
exporteras som ett arkivpaket som verifieras utan databasen.** Databasen är
alltså inte ensam källa till något som rör en underskrifts giltighet.

## 4.2 Entiteter

### Identitet och åtkomst

```
person            id, visningsnamn, (medlems-/personreferens), skapad, anteckning
                  ─ finns kvar för all historik, raderas inte (kan pseudonymiseras)
account           id, person_id, användarnamn, lösenordshash, totp, status(aktiv/avaktiverad), skapad
account_login     account_id, metod(password/oidc), subject        ← förberedelse för OIDC
session           id_hash, account_id, skapad, senast_använd, ip, user_agent
invitation        token_hash, person_id, roll, utgår, använd
permission        account_id, roll ∈ {admin, handläggare, läsare}
```

### Kryptografisk identitet

```
key               fingerprint (PK), algoritm, publik_nyckel_blob, skapad, utgår,
                  status(aktiv/återkallad/röjd/utgången), revocation_blob
key_binding       id, person_id, fingerprint, ändamål[], giltig_från, giltig_till,
                  registreringsbevis_blob (signerat registreringsuttalande),
                  bekräftelse_blob (+ .sig av organisationens certifieringsnyckel),
                  status(väntar/bekräftad/upphävd)
                  ─ "den kryptografiska identiteten" = person ↔ nyckel, bekräftad av organisationen
position          id, person_id, befattning (t.ex. "Ordförande"), från, till,
                  beslut_ref (version_id för protokollet som valde personen),
                  intyg_blob (befattningsintyg signerat av organisationen, valfritt)
```

En person kan ha flera nycklar, till exempel vid nyckelbyte, och en nyckel
kan i princip höra till flera organisationer. `key_binding` är alltid per
organisation, det vill säga per instans.

### Handlingar och bevis

```
document          id, diarienummer?, titel, kategori, sekretess(intern/begränsad), skapad_av, skapad
document_version  id, document_id, nummer, manifest_blob, manifest_sha256, status(utkast/låst),
                  skapad, låst_vid, låst_av
version_file      version_id, sökväg (NFC, '/'), blob_sha256, storlek, mediatyp, roll(huvud/bilaga)
attestation       id, version_id, typ, text, attestation_blob, attestation_sha256,
                  föregående_attestering_ids[], policy_blob, skapad, skapad_av
attestation_signer attestation_id, fingerprint, person_id, roll_i_attesteringen, krävs(bool)
signature         id, attestation_id, fingerprint, sig_blob, signerad_vid (enligt signaturen),
                  mottagen_vid (serverns klocka), verifierad(bool), verifieringsresultat(json)
timestamp_proof   signature_id, ots_blob (senaste versionen), status(väntar/komplett/verifierad/fel),
                  bitcoin_block, block_tid, senast_uppgraderad
```

**Det centrala:** en `document_version` med status `låst` kan aldrig ändras.
Databasen förhindrar det med en trigger som avbryter `UPDATE` och `DELETE`
på `version_file`, och på `manifest_*` när statusen är `låst`. En
attestering hänvisar till en version via `manifest_sha256`. Nya
attesteringar läggs till, gamla ändras aldrig.

### Ärenden

```
signing_case      id, titel, skapad_av, status(utkast/öppen/klar/avbruten), skapad, deadline?
case_attestation  case_id, attestation_id
case_requirement  case_id, attestation_id, typ(alla_listade / minst_n_av), n
```

Ärendet är arbetsflödet och attesteringen är beviset. Ett ärende kan
omfatta flera attesteringar, till exempel ett avtal som både ska
godkännas och mottagningsbekräftas. Kraven är medvetet enkla: "alla
listade" och "minst N av listade". Sekventiell ordning och villkor
införs inte.

### Händelselogg

```
event             seq (PK, ökande), tid, account_id?, typ, objekt, data(json),
                  prev_hash, hash = SHA-256(prev_hash || kanonisk(händelse))
log_anchor        seq, hash, ots_blob, organisationsstämpel_sig_blob
```

Loggen är en hashkedja. Huvudet tidsstämplas regelbundet med OTS och
stämplas med organisationens undernyckel (se 05 §7). Det gör inte att
radering *förhindras*, men den blir *upptäckbar* för den som har sparat ett
äldre huvud eller ett exporterat arkiv.

## 4.3 Livscykel

```
Utkast ─(ladda upp filer, metadata)─► Låst version ─(skapa attestering)─► Attestering (väntar på signaturer)
                                          │                                     │
                                          │                       signaturer + OTS kommer in
                                          │                                     ▼
                                          ├───────────────► Attestering (komplett) ─► Ärende klart
                                          │
                                          └─ senare: ny attestering (arkivattestering, bestyrkande, mottagning …)
Ny version  = ny document_version (nytt manifest). Den gamla versionen och dess attesteringar finns kvar.
```

Att låsa en version innebär att manifestet byggs och sparas som en blob.
Därefter är filerna fixerade.

## 4.4 Sökning

FTS5-tabell över titel, kategori, diarienummer, filnamn och
attesteringstext. Fulltext i dokumentinnehållet väntar till en senare
version.

## 4.5 Behörighet på dokumentnivå

MVP: alla inloggade med minst läsbehörighet ser handlingar med
`sekretess = intern`. Handlingar med `begränsad` syns bara för handläggare
och för personer som är tilldelade ett ärende för handlingen. Mer
finkornig styrning (ACL per handling) införs bara om ett faktiskt behov
uppstår.

## 4.6 Säkerhetskopiering och återställning

- `docctl backup <mål>` gör en konsistent kopia med `VACUUM INTO` och
  kopierar de blobbar som tillkommit. Blobbarna ändras aldrig, så de kan
  kopieras inkrementellt med rsync eller restic.
- `docctl export --all <mapp>` skriver varje handlings versioner som
  arkivpaket. Det är en säkerhetskopia som kan läsas och verifieras även
  utan docctl:s databas, och den bör tas regelbundet och förvaras offline.
- `docctl fsck` kontrollerar att varje blob har rätt hash, att varje
  hänvisning i databasen har en blob och att händelseloggens hashkedja är
  hel.
- Återställning: databasen och blobbarna återställs, sedan körs `fsck`.
  Signaturer som inkommit efter säkerhetskopian finns bara hos
  undertecknarna eller i exporterade paket. Det behöver stå i
  drifthandledningen.
