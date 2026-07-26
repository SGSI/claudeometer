package server

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"testing"

	"claudeometer-relay/signing"
)

// activeBorrow drives a full request→approve→pickup so the borrower holds an
// active (picked_up, in-window) borrow from the lender.
func activeBorrow(t *testing.T, s *Server, borrowerID string, borrowerPriv ed25519.PrivateKey, lenderID string, lenderPriv ed25519.PrivateKey) {
	t.Helper()
	reqBody, _ := json.Marshal(borrowRequestRequest{LenderID: lenderID, Hours: 2})
	rec := call(t, s, "POST", "/borrow/request", reqBody, borrowerID, borrowerPriv)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup request: %d %s", rec.Code, rec.Body.String())
	}
	var rr struct {
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rr)
	dec, _ := json.Marshal(borrowDecisionRequest{RequestID: rr.RequestID, Approve: true, Ciphertext: "Yg=="})
	if rec = call(t, s, "POST", "/borrow/decision", dec, lenderID, lenderPriv); rec.Code != http.StatusNoContent {
		t.Fatalf("setup approve: %d %s", rec.Code, rec.Body.String())
	}
	if rec = call(t, s, "GET", "/borrow/pickup/"+rr.RequestID, nil, borrowerID, borrowerPriv); rec.Code != http.StatusOK {
		t.Fatalf("setup pickup: %d %s", rec.Code, rec.Body.String())
	}
}

func TestBorrowRequestRequiresSharedTeam(t *testing.T) {
	s := newTestServer(t)
	aPub, aPriv, _ := signing.GenerateKeypair()
	bPub, bPriv, _ := signing.GenerateKeypair()
	aID := enroll(t, s, "Alice", "dev-a", aPub, aPriv)
	bID := enroll(t, s, "Bob", "dev-b", bPub, bPriv)
	_ = bPriv // no shared team between A and B

	reqBody, _ := json.Marshal(borrowRequestRequest{LenderID: bID, Hours: 2})
	if rec := call(t, s, "POST", "/borrow/request", reqBody, aID, aPriv); rec.Code != http.StatusForbidden {
		t.Fatalf("request without shared team: %d %s, want 403", rec.Code, rec.Body.String())
	}
}

func TestSingleActiveBorrowLock(t *testing.T) {
	s := newTestServer(t)
	aPub, aPriv, _ := signing.GenerateKeypair()
	bPub, bPriv, _ := signing.GenerateKeypair()
	cPub, cPriv, _ := signing.GenerateKeypair()
	aID := enroll(t, s, "Alice", "dev-a", aPub, aPriv)
	bID := enroll(t, s, "Bob", "dev-b", bPub, bPriv)
	cID := enroll(t, s, "Carol", "dev-c", cPub, cPriv)
	shareTeam(t, s, aID, bID, cID)

	activeBorrow(t, s, aID, aPriv, bID, bPriv) // A is now actively borrowing from B

	// The borrower can't start a second borrow — a device runs on one credential.
	toC, _ := json.Marshal(borrowRequestRequest{LenderID: cID, Hours: 2})
	if rec := call(t, s, "POST", "/borrow/request", toC, aID, aPriv); rec.Code != http.StatusConflict {
		t.Fatalf("second borrow by active borrower: %d, want 409", rec.Code)
	}
}

// A lender backs as many borrowers as they choose: the whole chain must succeed
// for a second borrower while the first is still active.
func TestLenderMayLendToMultipleBorrowers(t *testing.T) {
	s := newTestServer(t)
	aPub, aPriv, _ := signing.GenerateKeypair()
	bPub, bPriv, _ := signing.GenerateKeypair()
	cPub, cPriv, _ := signing.GenerateKeypair()
	aID := enroll(t, s, "Alice", "dev-a", aPub, aPriv)
	bID := enroll(t, s, "Bob", "dev-b", bPub, bPriv)
	cID := enroll(t, s, "Carol", "dev-c", cPub, cPriv)
	shareTeam(t, s, aID, bID, cID)

	activeBorrow(t, s, aID, aPriv, bID, bPriv) // A borrows from B

	// C borrows from the same lender, concurrently. activeBorrow fatals on any
	// non-success along request → approve → pickup, so reaching the end proves
	// every gate let the second borrower through.
	activeBorrow(t, s, cID, cPriv, bID, bPriv)

	if lending, err := s.store.IsLending(bID, s.now().Unix()); err != nil || !lending {
		t.Fatalf("lender should still read as lending: %v %v", lending, err)
	}
	rows, err := s.store.ListActiveBorrows(s.now().Unix())
	if err != nil {
		t.Fatalf("list active borrows: %v", err)
	}
	var fromB int
	for _, r := range rows {
		if r.LenderID == bID {
			fromB++
		}
	}
	if fromB != 2 {
		t.Fatalf("active borrows from B = %d, want 2", fromB)
	}
}

// No mutual swaps: if A runs on B's credential, B must not come to run on A's.
func TestSwapIsRefusedAtRequest(t *testing.T) {
	s := newTestServer(t)
	aPub, aPriv, _ := signing.GenerateKeypair()
	bPub, bPriv, _ := signing.GenerateKeypair()
	aID := enroll(t, s, "Alice", "dev-a", aPub, aPriv)
	bID := enroll(t, s, "Bob", "dev-b", bPub, bPriv)
	shareTeam(t, s, aID, bID)

	activeBorrow(t, s, aID, aPriv, bID, bPriv) // A borrows from B

	// B now asks to borrow from A — the reverse leg of the swap.
	bToA, _ := json.Marshal(borrowRequestRequest{LenderID: aID, Hours: 2})
	rec := call(t, s, "POST", "/borrow/request", bToA, bID, bPriv)
	if rec.Code != http.StatusConflict {
		t.Fatalf("swap request: %d %s, want 409", rec.Code, rec.Body.String())
	}
}

// The swap can also form after the request was made, so the gate is re-checked
// when the lender approves.
func TestSwapIsRefusedAtApproval(t *testing.T) {
	s := newTestServer(t)
	aPub, aPriv, _ := signing.GenerateKeypair()
	bPub, bPriv, _ := signing.GenerateKeypair()
	aID := enroll(t, s, "Alice", "dev-a", aPub, aPriv)
	bID := enroll(t, s, "Bob", "dev-b", bPub, bPriv)
	shareTeam(t, s, aID, bID)

	// B asks A first — allowed, nothing is active yet.
	bToA, _ := json.Marshal(borrowRequestRequest{LenderID: aID, Hours: 2})
	rec := call(t, s, "POST", "/borrow/request", bToA, bID, bPriv)
	if rec.Code != http.StatusOK {
		t.Fatalf("initial request: %d %s", rec.Code, rec.Body.String())
	}
	var rr struct {
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rr)

	// Meanwhile A starts borrowing from B, which would make approving a swap.
	activeBorrow(t, s, aID, aPriv, bID, bPriv)

	dec, _ := json.Marshal(borrowDecisionRequest{RequestID: rr.RequestID, Approve: true, Ciphertext: "Yg=="})
	if rec = call(t, s, "POST", "/borrow/decision", dec, aID, aPriv); rec.Code != http.StatusConflict {
		t.Fatalf("swap approval: %d %s, want 409", rec.Code, rec.Body.String())
	}

	// Rejecting it is still fine — only the credential handoff is blocked.
	rej, _ := json.Marshal(borrowDecisionRequest{RequestID: rr.RequestID, Approve: false})
	if rec = call(t, s, "POST", "/borrow/decision", rej, aID, aPriv); rec.Code != http.StatusNoContent {
		t.Fatalf("reject during swap: %d %s, want 204", rec.Code, rec.Body.String())
	}
}

func TestBorrowPickupRechecksSharedTeam(t *testing.T) {
	s := newTestServer(t)
	aPub, aPriv, _ := signing.GenerateKeypair()
	bPub, bPriv, _ := signing.GenerateKeypair()
	aID := enroll(t, s, "Alice", "dev-a", aPub, aPriv)
	bID := enroll(t, s, "Bob", "dev-b", bPub, bPriv)
	shareTeam(t, s, aID, bID)

	reqBody, _ := json.Marshal(borrowRequestRequest{LenderID: bID, Hours: 2})
	rec := call(t, s, "POST", "/borrow/request", reqBody, aID, aPriv)
	var rr struct {
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rr)
	dec, _ := json.Marshal(borrowDecisionRequest{RequestID: rr.RequestID, Approve: true, Ciphertext: "Yg=="})
	call(t, s, "POST", "/borrow/decision", dec, bID, bPriv)

	// Alice leaves the shared team before picking up → pickup must be refused.
	if _, err := s.store.RemoveMember("shared", aID); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	if rec = call(t, s, "GET", "/borrow/pickup/"+rr.RequestID, nil, aID, aPriv); rec.Code != http.StatusForbidden {
		t.Fatalf("pickup after leaving team: %d, want 403", rec.Code)
	}
}
