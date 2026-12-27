package account

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json" // the package webauthn has its rules for the fields from this version
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Key is a passkey of a person. The site has only the public half of it, so nobody can sign in with what the database has.
type Key struct {
	ID   id.ID     `json:"id"`
	Name string    `json:"name"`
	Made time.Time `json:"made"`
	Seen time.Time `json:"seen,omitzero"` // the last sign-in with it
}

const (
	maxKeys       = 20
	challengeTime = 5 * time.Minute // for the person to find the phone or the key
)

// CheckURL reads the address of a site, as https://learn.example, and returns it without a slash at the end.
func CheckURL(address string) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(address, "/"))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || *u != (url.URL{Scheme: u.Scheme, Host: u.Host}) {
		return "", errors.New("the address of a site is only its start, as https://learn.example")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// newKeys returns nil when a browser makes no passkeys for the address: it needs a name and HTTPS, or the own computer.
func newKeys(address, name string) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	if _, err := netip.ParseAddr(host); err == nil || u.Scheme != "https" && host != "localhost" {
		return nil, nil
	}
	return webauthn.New(&webauthn.Config{
		RPID: host, RPDisplayName: name, RPOrigins: []string{address},
		// The passkey is the only thing that a person needs, so it must know the account, and the device must ask for a finger, a face or a PIN.
		AuthenticatorSelection: protocol.AuthenticatorSelection{ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: new(true), UserVerification: protocol.VerificationRequired},
		AttestationPreference:  protocol.PreferNoAttestation,
		Timeouts:               webauthn.TimeoutsConfig{Login: webauthn.TimeoutConfig{Timeout: challengeTime}, Registration: webauthn.TimeoutConfig{Timeout: challengeTime}},
	})
}

// URL returns the address of the site, or an empty string when the host did not give one.
func (s *Service) URL() string { return s.opt.URL }

// HasKeys says whether people can use passkeys here.
func (s *Service) HasKeys() bool { return s.keys != nil }

var (
	noKeys    = errs.New(errs.Off, "this site has no passkeys")
	errNobody = errors.New("account: this person does not exist")
)

// holder is a person for the package webauthn.
type holder struct {
	user
	keys []webauthn.Credential
}

func (h holder) WebAuthnID() []byte                         { return binary.BigEndian.AppendUint64(nil, uint64(h.ID)) }
func (h holder) WebAuthnName() string                       { return h.Handle }
func (h holder) WebAuthnDisplayName() string                { return h.Name }
func (h holder) WebAuthnCredentials() []webauthn.Credential { return h.keys }

// holder returns a person with the passkeys, or the error errNobody.
func (s *Service) holder(tx *db.Tx, person id.ID) (h holder, err error) {
	list, err := tx.All[user]("SELECT "+userColumns+" FROM account_user WHERE id = ?", person)
	if err != nil {
		return h, err
	}
	if len(list) == 0 {
		return h, errNobody
	}
	h.user = list[0]
	for data, err := range tx.Rows[string]("SELECT data FROM account_key WHERE person = ? ORDER BY id", person) {
		if err != nil {
			return h, err
		}
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			return h, err
		}
		h.keys = append(h.keys, c)
	}
	return h, nil
}

// ask stores a challenge. An answer to it has the challenge in it, so the browser needs no other name for it.
func (s *Service) ask(tx *db.Tx, person id.ID, session *webauthn.SessionData) error {
	data, err := json.Marshal(session)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM account_challenge WHERE ends <= ?", s.now()); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO account_challenge (challenge, person, data, ends) VALUES (?, ?, ?, ?)", session.Challenge, person, string(data), s.now().Add(challengeTime))
	return err
}

// asked returns a challenge and deletes it, so that an answer works one time.
func (s *Service) asked(tx *db.Tx, person id.ID, challenge string) (session webauthn.SessionData, err error) {
	list, err := tx.All[string]("DELETE FROM account_challenge WHERE challenge = ? AND person = ? AND ends > ? RETURNING data", challenge, person, s.now())
	if err != nil {
		return session, err
	}
	if len(list) == 0 {
		return session, errs.New(errs.Conflict, "this took too long. Try again")
	}
	return session, json.Unmarshal([]byte(list[0]), &session)
}

// AskNewKey starts a new passkey. The answer is JSON for PublicKeyCredential.parseCreationOptionsFromJSON in a browser. It asks for the password, because a thief of the session must not add a way in.
func (s *Service) AskNewKey(ctx context.Context, person id.ID, password string, dev Device) (options []byte, err error) {
	if s.keys == nil {
		return nil, noKeys
	}
	if _, err := s.check(ctx, person, password, dev); err != nil {
		return nil, err
	}
	return options, s.db.Write(ctx, func(tx *db.Tx) error {
		h, err := s.holder(tx, person)
		if err != nil {
			return err
		}
		if len(h.keys) >= maxKeys {
			return errs.New(errs.TooMany, "you can have %d passkeys at most", maxKeys)
		}
		var have []protocol.CredentialDescriptor
		for _, c := range h.keys {
			have = append(have, c.Descriptor())
		}
		ask, session, err := s.keys.BeginRegistration(h, webauthn.WithExclusions(have))
		if err != nil {
			return err
		}
		if options, err = json.Marshal(ask.Response); err != nil {
			return err
		}
		return s.ask(tx, person, session)
	})
}

// AddKey stores the passkey that a browser made after AskNewKey. The answer is the JSON of the PublicKeyCredential. An empty name becomes the name of the device.
func (s *Service) AddKey(ctx context.Context, person id.ID, name string, answer []byte, dev Device) (k Key, err error) {
	if s.keys == nil {
		return k, noKeys
	}
	if strings.TrimSpace(name) == "" {
		name = "Passkey"
		if dev.Name != "" {
			name = dev.Name[:min(len(dev.Name), 60)]
		}
	}
	if name, err = cleanName(name); err != nil {
		return k, err
	}
	a, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return k, errs.Wrap(errs.Invalid, err, "the browser made no passkey that works here. Try again")
	}
	k = Key{ID: s.opt.IDs.Next(), Name: name, Made: s.now()}
	return k, s.db.Write(ctx, func(tx *db.Tx) error {
		session, err := s.asked(tx, person, a.Response.CollectedClientData.Challenge)
		if err != nil {
			return err
		}
		h, err := s.holder(tx, person)
		if err != nil {
			return err
		}
		c, err := s.keys.CreateCredential(h, session, a)
		if err != nil {
			return errs.Wrap(errs.Invalid, err, "the browser made no passkey that works here. Try again")
		}
		c.Attestation = webauthn.CredentialAttestation{} // the site did not ask which device it is
		data, err := json.Marshal(c)
		if err != nil {
			return err
		}
		n, err := tx.Exec("INSERT INTO account_key (id, key, person, name, data, made, seen) VALUES (?, ?, ?, ?, ?, ?, 0) ON CONFLICT (key) DO NOTHING", k.ID, keyName(c.ID), person, k.Name, string(data), k.Made)
		if err == nil && n == 0 {
			err = errs.New(errs.Conflict, "the site knows this passkey already")
		}
		return err
	})
}

func keyName(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

// Keys returns the passkeys of a person, the first one first.
func (s *Service) Keys(ctx context.Context, person id.ID) (list []Key, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = keys(tx, person)
		return err
	})
	return list, err
}

func keys(tx *db.Tx, person id.ID) ([]Key, error) {
	return tx.All[Key]("SELECT id, name, made, seen FROM account_key WHERE person = ? ORDER BY id", person)
}

// EndKey deletes a passkey of a person. The sessions stay.
func (s *Service) EndKey(ctx context.Context, person, key id.ID) error {
	return s.exec(ctx, "DELETE FROM account_key WHERE id = ? AND person = ?", key, person)
}

// AskKey starts a sign-in with a passkey. The answer is JSON for PublicKeyCredential.parseRequestOptionsFromJSON in a browser. It names no person, because the passkey knows its account.
func (s *Service) AskKey(ctx context.Context) (options []byte, err error) {
	if s.keys == nil {
		return nil, noKeys
	}
	ask, session, err := s.keys.BeginDiscoverableLogin()
	if err != nil {
		return nil, err
	}
	if options, err = json.Marshal(ask.Response); err != nil {
		return nil, err
	}
	return options, s.db.Write(ctx, func(tx *db.Tx) error { return s.ask(tx, 0, session) })
}

// SignInKey is SignIn with a passkey in place of the name and the password. The answer is the JSON of the PublicKeyCredential that a browser made after AskKey.
func (s *Service) SignInKey(ctx context.Context, answer []byte, dev Device) (token string, err error) {
	if s.keys == nil {
		return "", noKeys
	}
	a, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return "", errs.Wrap(errs.SignIn, err, "this passkey does not work here. Sign in with your password")
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		session, err := s.asked(tx, 0, a.Response.CollectedClientData.Challenge)
		if err != nil {
			return err
		}
		var h holder
		var broken error // of the database, which is not the fault of the passkey
		_, c, err := s.keys.ValidatePasskeyLogin(func(_, person []byte) (webauthn.User, error) {
			if len(person) != 8 {
				return nil, errNobody
			}
			var err error
			if h, err = s.holder(tx, id.ID(binary.BigEndian.Uint64(person))); err != nil && !errors.Is(err, errNobody) {
				broken = err
			}
			return h, err
		}, session, a)
		if broken != nil {
			return broken
		}
		if err != nil {
			return errs.Wrap(errs.SignIn, err, "this passkey does not work here. Sign in with your password")
		}
		if c.Authenticator.CloneWarning {
			return errs.New(errs.SignIn, "somebody may have a copy of this passkey. Sign in with your password and remove it")
		}
		data, err := json.Marshal(c)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE account_key SET data = ?, seen = ? WHERE key = ? AND person = ?", string(data), s.now(), keyName(c.ID), h.ID); err != nil {
			return err
		}
		token, err = s.start(tx, h.user, dev)
		return err
	})
	return token, err
}
