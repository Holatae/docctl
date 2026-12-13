package seal

import "fmt"

// Outcome är utfallet av en kontroll eller av hela verifieringen.
type Outcome string

const (
	// OutcomePassed betyder att kontrollen gick igenom.
	OutcomePassed Outcome = "godkänd"
	// OutcomeFailed betyder att kontrollen visar att något är fel, t.ex.
	// en ändrad fil eller en ogiltig signatur.
	OutcomeFailed Outcome = "underkänd"
	// OutcomeIndeterminate betyder att underlaget inte räcker för att
	// avgöra kontrollen, t.ex. att ingen betrodd nyckel angavs eller att
	// tidsbeviset saknas. Det är inte detsamma som att något är fel.
	OutcomeIndeterminate Outcome = "kan inte fastställas"
)

// CheckID identifierar en kontroll i verifieringen.
type CheckID string

const (
	// CheckIntegrity: alla filer stämmer med manifestet och inga filer
	// saknas eller har lagts till.
	CheckIntegrity CheckID = "integritet"
	// CheckSignature: signaturerna över manifestet är kryptografiskt
	// giltiga och gjorda med de nycklar manifestet anger.
	CheckSignature CheckID = "signatur"
	// CheckKey: signeringsnycklarna var giltiga när signaturerna skapades,
	// använder godtagbara algoritmer och är inte hårt återkallade.
	CheckKey CheckID = "nyckel"
	// CheckIdentity: signerarna matchar betrodda fingeravtryck eller
	// nycklar. En nyckel som bara följer med arkivet räcker inte.
	CheckIdentity CheckID = "identitet"
	// CheckRequirements: alla signerare som manifestet kräver har
	// signerat. Bara för arkiv med flera signerare (formatversion 2).
	CheckRequirements CheckID = "krav"
	// CheckTimestamp: signaturerna har tidsbevis som har verifierats.
	CheckTimestamp CheckID = "tidsbevis"
)

// Check är resultatet av en kontroll.
type Check struct {
	ID      CheckID
	Outcome Outcome
	// Reasons motiverar utfallet. Tom för en godkänd kontroll utan
	// anmärkningar.
	Reasons []string
}

// requiredChecks är kontrollerna som måste vara godkända för att hela
// verifieringen ska bli godkänd (docs/manifest-format.md avsnitt 7).
// Tidsbeviset krävs inte, eftersom det ofta inte kan kontrolleras utan en
// Bitcoin-nod. Det redovisas ändå.
var requiredChecks = map[CheckID]bool{
	CheckIntegrity:    true,
	CheckSignature:    true,
	CheckKey:          true,
	CheckIdentity:     true,
	CheckRequirements: true,
}

// Outcome sammanfattar verifieringen:
//   - OutcomeFailed om någon kontroll är underkänd,
//   - OutcomePassed om integritet, signatur, nyckel, identitet och (för
//     flera signerare) krav är godkända och OK returnerar true,
//   - annars OutcomeIndeterminate.
//
// Godkänd innebär alltid att OK returnerar true.
func (r *Report) Outcome() Outcome {
	passed := r.OK()
	for _, c := range r.Checks {
		if c.Outcome == OutcomeFailed {
			return OutcomeFailed
		}
		if requiredChecks[c.ID] && c.Outcome != OutcomePassed {
			passed = false
		}
	}
	if passed && len(r.Checks) > 0 {
		return OutcomePassed
	}
	return OutcomeIndeterminate
}

// Check returnerar kontrollen id, eller false om den inte ingick.
func (r *Report) Check(id CheckID) (Check, bool) {
	for _, c := range r.Checks {
		if c.ID == id {
			return c, true
		}
	}
	return Check{}, false
}

// findings samlar det som kommer fram under verifieringen per kontroll,
// innan Checks sammanställs av evaluate.
type findings struct {
	failed       map[CheckID][]string
	undetermined map[CheckID][]string
}

func (f *findings) add(m *map[CheckID][]string, id CheckID, msg string) {
	if *m == nil {
		*m = map[CheckID][]string{}
	}
	(*m)[id] = append((*m)[id], msg)
}

// fail registrerar ett fel som underkänner kontrollen id och arkivet.
func (r *Report) fail(id CheckID, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	r.Problems = append(r.Problems, msg)
	r.found.add(&r.found.failed, id, msg)
}

// missing registrerar att underlag saknas för kontrollen id på ett sätt
// som gör att arkivet inte kan godkännas, t.ex. att en signerare inte har
// signerat. Kontrollen blir "kan inte fastställas".
func (r *Report) missing(id CheckID, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	r.Problems = append(r.Problems, msg)
	r.found.add(&r.found.undetermined, id, msg)
}

// undetermined registrerar att kontrollen id inte kan avgöras, utan att
// det påverkar OK.
func (r *Report) undetermined(id CheckID, format string, args ...any) {
	r.found.add(&r.found.undetermined, id, fmt.Sprintf(format, args...))
}

// evaluate sammanställer Checks utifrån det som registrerats och rapportens
// fält. Den anropas när verifieringen, inklusive tidsbevisen, är klar.
func (r *Report) evaluate() {
	multi := r.Manifest != nil && r.Manifest.FormatVersion == FormatVersionMultiSigner

	for _, f := range r.Modified {
		r.found.add(&r.found.failed, CheckIntegrity, "ändrad: "+f)
	}
	for _, f := range r.Missing {
		r.found.add(&r.found.failed, CheckIntegrity, "saknas: "+f)
	}
	for _, f := range r.Unexpected {
		r.found.add(&r.found.failed, CheckIntegrity, "finns inte i manifestet: "+f)
	}

	signed := 0
	trusted := 0
	if multi {
		for _, s := range r.Signers {
			if s.State == SignerSigned {
				signed++
				if s.Trusted {
					trusted++
				}
			}
		}
	} else if r.SignatureValid {
		signed = 1
		if r.Trusted {
			trusted = 1
		}
	}

	ids := []CheckID{CheckIntegrity, CheckSignature, CheckKey, CheckIdentity}
	if multi {
		ids = append(ids, CheckRequirements)
	}
	ids = append(ids, CheckTimestamp)

	r.Checks = nil
	for _, id := range ids {
		c := Check{ID: id}
		switch {
		case len(r.found.failed[id]) > 0:
			c.Outcome = OutcomeFailed
			c.Reasons = append(c.Reasons, r.found.failed[id]...)
		case len(r.found.undetermined[id]) > 0:
			c.Outcome = OutcomeIndeterminate
			c.Reasons = append(c.Reasons, r.found.undetermined[id]...)
		default:
			c.Outcome, c.Reasons = r.defaultOutcome(id, signed, trusted)
		}
		r.Checks = append(r.Checks, c)
	}
}

// defaultOutcome avgör en kontroll som inget fel eller saknat underlag har
// registrerats för.
func (r *Report) defaultOutcome(id CheckID, signed, trusted int) (Outcome, []string) {
	switch id {
	case CheckIntegrity:
		if r.Manifest == nil {
			return OutcomeIndeterminate, []string{"manifestet kunde inte läsas"}
		}
		return OutcomePassed, nil
	case CheckSignature:
		if signed == 0 {
			return OutcomeIndeterminate, []string{"det finns ingen giltig signatur att kontrollera"}
		}
		return OutcomePassed, nil
	case CheckKey:
		if signed == 0 {
			return OutcomeIndeterminate, []string{"nyckeln kan inte bedömas utan en giltig signatur"}
		}
		return OutcomePassed, nil
	case CheckIdentity:
		if signed == 0 {
			return OutcomeIndeterminate, []string{"identiteten kan inte bedömas utan en giltig signatur"}
		}
		if trusted < signed {
			return OutcomeIndeterminate, []string{"signeraren är inte kontrollerad mot ett betrott fingeravtryck eller en betrodd nyckel. En nyckel som följer med arkivet bevisar inte vem som signerade"}
		}
		return OutcomePassed, nil
	case CheckRequirements:
		return OutcomePassed, nil
	case CheckTimestamp:
		switch r.Timestamp {
		case TimestampVerified:
			return OutcomePassed, nil
		case TimestampMissing:
			return OutcomeIndeterminate, []string{"tidsbevis saknas. Signaturens tid är signerarens eget påstående"}
		case TimestampFailed:
			// ots skiljer inte på ett ogiltigt bevis och ett som väntar på
			// bekräftelse eller saknar en Bitcoin-nod att kontrollera mot.
			return OutcomeIndeterminate, []string{"tidsbeviset kunde inte verifieras med ots. Det kan vara ogiltigt eller ännu inte bekräftat"}
		default:
			return OutcomeIndeterminate, []string{"tidsbeviset är inte kontrollerat"}
		}
	}
	return OutcomeIndeterminate, nil
}
