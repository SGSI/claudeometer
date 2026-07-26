// Command deploysmoke verifies a running relay's current behaviour end-to-end:
// the weekly-reset field round-tripping through /usage → /board (0.5.0), one
// lender backing two concurrent borrowers, and the refusal of a mutual account
// swap (0.4.0).
//
// Everything happens inside a throwaway private team named after the run's
// timestamp, so the enrolled test users share no team with anyone real and never
// appear on a genuine board (`/board` is scoped to shared teams).
//
//	go run ./cmd/deploysmoke http://your-relay:8080
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"claudeometer-relay/signing"
)

const dummyCiphertext = "ZHVtbXktc2VhbGVkLWJsb2I="

type user struct {
	name string
	id   string
	priv ed25519.PrivateKey
}

func main() {
	base := "http://localhost:8080"
	if len(os.Args) > 1 {
		base = os.Args[1]
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	team := "smoke-" + ts
	password := "smoke-pw-" + ts

	// B is the lender; A and C both borrow from B.
	a := enroll(base, "smoke-A-"+ts, ts)
	b := enroll(base, "smoke-B-"+ts, ts)
	c := enroll(base, "smoke-C-"+ts, ts)
	fmt.Printf("enrolled A=%s B=%s C=%s\n", a.id, b.id, c.id)

	body, _ := json.Marshal(map[string]any{"name": team, "visibility": "private", "password": password})
	doReq(base, "POST", "/teams", body, b, 200, nil)
	join, _ := json.Marshal(map[string]any{"password": password})
	doReq(base, "POST", "/teams/"+team+"/join", join, a, 200, nil)
	doReq(base, "POST", "/teams/"+team+"/join", join, c, 200, nil)
	fmt.Printf("team %q created, A and C joined\n", team)

	// --- 0. weekly reset round-trips through /usage → /board ---
	const weekReset = 1893800000
	const fiveReset = 1893456000
	usage, _ := json.Marshal(map[string]any{
		"fiveHourPct": 12.5, "sevenDayPct": 34.0,
		"resetAt": fiveReset, "sevenDayResetAt": weekReset, "availableToLend": true,
	})
	doReq(base, "POST", "/usage", usage, a, 204, nil)
	// And a post that omits it, to prove the relay stores NULL rather than 0.
	legacy, _ := json.Marshal(map[string]any{
		"fiveHourPct": 5.0, "sevenDayPct": 6.0, "resetAt": fiveReset, "availableToLend": true,
	})
	doReq(base, "POST", "/usage", legacy, c, 204, nil)

	var usageBoard []struct {
		UserID          string   `json:"userId"`
		SevenDayPct     *float64 `json:"sevenDayPct"`
		ResetAt         *int64   `json:"resetAt"`
		SevenDayResetAt *int64   `json:"sevenDayResetAt"`
	}
	doReq(base, "GET", "/board?team="+team, nil, a, 200, &usageBoard)
	var checkedA, checkedC bool
	for _, row := range usageBoard {
		switch row.UserID {
		case a.id:
			if row.SevenDayResetAt == nil || *row.SevenDayResetAt != weekReset {
				log.Fatalf("A.sevenDayResetAt = %v, want %d", row.SevenDayResetAt, weekReset)
			}
			if row.ResetAt == nil || *row.ResetAt != fiveReset {
				log.Fatalf("A.resetAt = %v, want %d (windows must not be swapped)", row.ResetAt, fiveReset)
			}
			checkedA = true
		case c.id:
			if row.SevenDayResetAt != nil {
				log.Fatalf("C.sevenDayResetAt = %d, want null when omitted", *row.SevenDayResetAt)
			}
			checkedC = true
		}
	}
	if !checkedA || !checkedC {
		log.Fatalf("board did not contain both posters (A=%v C=%v)", checkedA, checkedC)
	}
	fmt.Printf("weekly reset round-tripped (A=%d, C=null when omitted)  <- 0.5.0 field works\n", weekReset)

	// --- 1. multi-lend: B backs A and C at the same time ---
	borrow(base, a, b, "A")
	fmt.Println("A is now actively borrowing from B")
	borrow(base, c, b, "C")
	fmt.Println("C ALSO borrowing from B concurrently  <- multi-lend works")

	// The board must report both borrowers on B's `lendingTo`.
	var board []struct {
		UserID    string   `json:"userId"`
		LendingTo []string `json:"lendingTo"`
	}
	doReq(base, "GET", "/board?team="+team, nil, b, 200, &board)
	for _, row := range board {
		if row.UserID == b.id {
			if len(row.LendingTo) != 2 {
				log.Fatalf("B.lendingTo = %v, want 2 borrowers", row.LendingTo)
			}
			fmt.Printf("board shows B lending to %v\n", row.LendingTo)
		}
	}

	// --- 2. no swaps: B cannot borrow back from A ---
	swap, _ := json.Marshal(map[string]any{"lenderId": a.id, "hours": 2})
	code, msg := send(base, "POST", "/borrow/request", swap, b)
	if code != http.StatusConflict {
		log.Fatalf("swap request: got %d %s, want 409", code, msg)
	}
	fmt.Printf("B→A swap request refused with 409: %s\n", msg)

	// A third party is still free to ask A, proving the refusal is pairwise and
	// not a blanket "A is busy" lock.
	//
	// A is mid-borrow so cannot lend, but the *request* must be accepted; only a
	// swap is refused up front.
	d := enroll(base, "smoke-D-"+ts, ts)
	doReq(base, "POST", "/teams/"+team+"/join", join, d, 200, nil)
	ask, _ := json.Marshal(map[string]any{"lenderId": a.id, "hours": 2})
	if code, msg = send(base, "POST", "/borrow/request", ask, d); code != http.StatusOK {
		log.Fatalf("D→A request: got %d %s, want 200", code, msg)
	}
	fmt.Println("D→A request accepted  <- refusal is pairwise, not a lender lock")

	fmt.Println("\nMULTI-LEND SMOKE OK")
}

// borrow drives request → approve → pickup so borrower ends up actively
// borrowing from lender.
func borrow(base string, borrower, lender user, label string) {
	var req struct {
		RequestID string `json:"requestId"`
	}
	body, _ := json.Marshal(map[string]any{"lenderId": lender.id, "hours": 2})
	doReq(base, "POST", "/borrow/request", body, borrower, 200, &req)

	dec, _ := json.Marshal(map[string]any{"requestId": req.RequestID, "approve": true, "ciphertext": dummyCiphertext})
	doReq(base, "POST", "/borrow/decision", dec, lender, 204, nil)

	var pick struct {
		Ciphertext string `json:"ciphertext"`
	}
	doReq(base, "GET", "/borrow/pickup/"+req.RequestID, nil, borrower, 200, &pick)
	if pick.Ciphertext != dummyCiphertext {
		log.Fatalf("%s pickup returned %q", label, pick.Ciphertext)
	}
}

func enroll(base, name, ts string) user {
	pub, priv, _ := signing.GenerateKeypair()
	// The relay stores the encryption key opaquely, so any 32-byte value works.
	enc := make([]byte, 32)
	copy(enc, name)
	body, _ := json.Marshal(map[string]string{
		"displayName":      name,
		"signingPubKey":    signing.PublicKeyB64(pub),
		"encryptionPubKey": base64.StdEncoding.EncodeToString(enc),
		"deviceId":         name + "-dev-" + ts,
	})
	u := user{name: name, priv: priv}
	var resp struct {
		UserID string `json:"userId"`
	}
	doReq(base, "POST", "/enroll", body, u, 200, &resp)
	u.id = resp.UserID
	return u
}

func doReq(base, method, path string, body []byte, u user, wantStatus int, out any) {
	code, data := send(base, method, path, body, u)
	if code != wantStatus {
		log.Fatalf("%s %s as %s: want %d, got %d: %s", method, path, u.name, wantStatus, code, data)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(data), out); err != nil {
			log.Fatalf("decode %s %s: %v (%s)", method, path, err, data)
		}
	}
}

func send(base, method, path string, body []byte, u user) (int, string) {
	// Signature covers the path only, without the query string (PROTOCOL.md).
	signPath := path
	if i := bytes.IndexByte([]byte(path), '?'); i >= 0 {
		signPath = path[:i]
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sum := sha256.Sum256(body)
	msg := method + "\n" + signPath + "\n" + ts + "\n" + hex.EncodeToString(sum[:])
	sig := ed25519.Sign(u.priv, []byte(msg))

	req, err := http.NewRequest(method, base+path, bytes.NewReader(body))
	if err != nil {
		log.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Signature", base64.StdEncoding.EncodeToString(sig))
	if u.id != "" {
		req.Header.Set("X-User-Id", u.id)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}
