package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/textproto"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/store"
	"spindle.local/spindle/internal/wire"
)

// QueuedError means the immutable request is durable but NNTP has not yet
// confirmed it. HTTP clients receive 202 and may safely close the draft.
type QueuedError struct {
	OperationID string
	Cause       error
}

func (e *QueuedError) Error() string {
	return "Decision queued on this device. It will retry when the archive is available."
}
func (e *QueuedError) Unwrap() error { return ErrUnavailable }

type PendingOperation struct {
	NeedsOriginal bool   `json:"needs_original,omitempty"`
	ID            string `json:"id"`
	MessageID     string `json:"message_id"`
	Subject       string `json:"subject"`
	State         string `json:"state"`
}

type pendingArticle struct {
	Article      domain.Article `json:"article"`
	Announcement string         `json:"announcement"`
	Origin       string         `json:"origin"`
	TicketID     string         `json:"ticket_id,omitempty"`
}

type ResurrectionOptions struct {
	SourceEventIDs []string
	Attachments    []domain.MediaRef
}

// Resurrect retains the complete source snapshot before the first network
// call. Retries no longer depend on messages remaining in the live window.
func (w *Workspace) Resurrect(ctx context.Context, operationID string, ids []string, title, summary string, options ...ResurrectionOptions) (domain.Article, error) {
	var option ResurrectionOptions
	if len(options) > 1 {
		return domain.Article{}, errors.New("one resurrection option set is supported")
	}
	if len(options) == 1 {
		option = options[0]
	}
	useEvents := len(option.SourceEventIDs) > 0
	if useEvents {
		if len(ids) > 0 {
			return domain.Article{}, errors.New("select source events or legacy message IDs, not both")
		}
		ids = option.SourceEventIDs
	}
	attachments, err := canonicalAttachments(option.Attachments)
	if err != nil {
		return domain.Article{}, err
	}
	if !domain.ValidRequestID(operationID) {
		return domain.Article{}, errors.New("operationID must be a valid request ID")
	}
	if err := domain.ValidateText(title, 120, false); err != nil {
		return domain.Article{}, err
	}
	if err := domain.ValidateText(summary, 4000, true); err != nil {
		return domain.Article{}, err
	}
	if len(ids) == 0 || len(ids) > 12 {
		return domain.Article{}, errors.New("select between 1 and 12 messages")
	}
	keys := append([]string(nil), ids...)
	sort.Strings(keys)
	if len(slices.Compact(append([]string(nil), keys...))) != len(keys) {
		return domain.Article{}, errors.New("duplicate source selection")
	}
	w.op.Lock()
	defer w.op.Unlock()
	defer w.updatePending()
	messageID := domain.ArticleID("resurrect:op", w.config.WorkspaceID, operationID)
	hash := store.PayloadHash(messageID, strings.Join(keys, "\x00"), strings.TrimSpace(title), strings.TrimSpace(summary))
	if useEvents {
		hash = store.PayloadHash("source-events-v1", hash)
	}
	hash = withAttachmentHash(hash, attachments)
	old, err := w.db.Get(ctx, w.config.WorkspaceID, operationID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return domain.Article{}, err
	}
	if err == nil && old.Payload != "" {
		if old.PayloadHash != hash {
			return domain.Article{}, ErrConflict
		}
		return w.executeOperation(ctx, old)
	}

	var messages []domain.Message
	if useEvents {
		messages, err = w.db.SourceEvents(ctx, w.config.WorkspaceID, keys)
	} else {
		messages, err = w.db.SourceMessages(ctx, w.config.WorkspaceID, receiptNetwork(w.config), keys)
	}
	if err != nil {
		return domain.Article{}, err
	}
	var body strings.Builder
	body.WriteString(strings.TrimSpace(summary))
	body.WriteString("\n\n--- Context from " + domain.Channel + " ---\n")
	ordered := []string{}
	for _, m := range messages {
		key := m.ID
		if useEvents {
			key = m.EventID
		}
		if slices.Contains(keys, key) {
			fmt.Fprintf(&body, "\n[%s] %s: %s\n", m.Time.UTC().Format("15:04:05 UTC"), m.Author, m.Text)
			ordered = append(ordered, m.ID)
		}
	}
	if len(ordered) != len(ids) {
		return domain.Article{}, errors.New("a selected message was not received by this workspace")
	}
	a := domain.Article{ID: messageID, Subject: strings.TrimSpace(title), Author: w.config.Nick,
		Group: domain.Group, Time: time.Now().UTC().Truncate(time.Second), Body: strings.TrimSpace(body.String()),
		SourceIDs: ordered, Sources: append([]domain.Message(nil), messages...), Origin: "resurrected", Attachments: attachments}
	if old.ID != "" {
		if len(attachments) > 0 {
			return domain.Article{}, ErrConflict
		}
		// Legacy operations never captured structured identities. Preserve that
		// boundary when comparing their original article and payload hash.
		a.Sources = nil
		// Old versions hashed the source body but did not persist it. A manual
		// retry can upgrade that record only after matching its original hash.
		legacyHash := store.PayloadHash(messageID, strings.Join(ordered, "\x00"), title, a.Body)
		if old.PayloadHash != legacyHash {
			return domain.Article{}, ErrConflict
		}
		if old.State == store.StateSaved {
			if saved, ok := w.Article(messageID); ok {
				return saved, nil
			}
		}
	}
	return w.reserveArticle(ctx, operationID, hash, old, pendingArticle{Article: a,
		Announcement: "Saved decision: " + a.Subject, Origin: "archive"})
}

func (w *Workspace) Reply(ctx context.Context, rootID, text, requestID string, attachments ...domain.MediaRef) (domain.Article, error) {
	w.op.Lock()
	defer w.op.Unlock()
	return w.reply(ctx, rootID, rootID, text, requestID, "terminal", "", attachments...)
}

// ReplyTo answers parentID, which must be the root or a reply in the same
// visible thread. Reply answers the root.
func (w *Workspace) ReplyTo(ctx context.Context, rootID, parentID, text, requestID string, attachments ...domain.MediaRef) (domain.Article, error) {
	w.op.Lock()
	defer w.op.Unlock()
	return w.reply(ctx, rootID, parentID, text, requestID, "terminal", "", attachments...)
}

// RetryOperation retries an immutable submitted draft by its original ID.
func (w *Workspace) RetryOperation(ctx context.Context, id string) (domain.Article, error) {
	w.op.Lock()
	defer w.op.Unlock()
	defer w.updatePending()
	op, err := w.db.Get(ctx, w.config.WorkspaceID, id)
	if err != nil {
		return domain.Article{}, err
	}
	return w.executeOperation(ctx, op)
}

func (w *Workspace) reply(ctx context.Context, rootID, parentID, text, requestID, origin, ticketID string, refs ...domain.MediaRef) (domain.Article, error) {
	defer w.updatePending()
	attachments, err := canonicalAttachments(refs)
	if err != nil {
		return domain.Article{}, err
	}
	if !domain.ValidRequestID(requestID) {
		return domain.Article{}, errors.New("a request ID is required")
	}
	if err := domain.ValidateText(text, 4000, true); err != nil {
		return domain.Article{}, err
	}
	text = strings.TrimSpace(text)
	messageID := domain.ArticleID("reply:"+origin, w.config.WorkspaceID, requestID)
	if parentID == "" {
		parentID = rootID
	}
	hash := store.PayloadHash(messageID, rootID, text)
	if parentID != rootID {
		// Replies to the root keep their original hash, so saved operations
		// from before nested replies still match on retry.
		hash = store.PayloadHash(messageID, rootID, text, "parent-v1", parentID)
	}
	hash = withAttachmentHash(hash, attachments)
	old, err := w.db.Get(ctx, w.config.WorkspaceID, requestID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return domain.Article{}, err
	}
	if old.ID != "" {
		if old.PayloadHash != hash {
			return domain.Article{}, ErrConflict
		}
		if old.Payload != "" {
			return w.executeOperation(ctx, old)
		}
	}
	root, ok := w.Article(rootID)
	if !ok || len(root.References) != 0 {
		return domain.Article{}, errors.New("decision not found")
	}
	references := []string{root.ID}
	if parentID != rootID {
		parent, ok := w.Article(parentID)
		if !ok || len(parent.References) == 0 || parent.References[0] != root.ID {
			return domain.Article{}, errors.New("parent not found in this thread")
		}
		references = domain.ReplyReferences(parent)
	}
	a := domain.Article{ID: messageID, Subject: "Re: " + root.Subject, Author: w.config.Nick,
		Group: domain.Group, Time: time.Now().UTC().Truncate(time.Second), Body: text,
		References: references, Origin: origin, Attachments: attachments}
	return w.reserveArticle(ctx, requestID, hash, old, pendingArticle{Article: a, Origin: origin, TicketID: ticketID,
		Announcement: "[" + origin + "] " + strings.ReplaceAll(text, "\n", " / ") + " · " + root.Subject})
}

func (w *Workspace) reserveArticle(ctx context.Context, id, hash string, old store.Operation, payload pendingArticle) (domain.Article, error) {
	if err := wire.ValidateArticle(payload.Article); err != nil {
		return domain.Article{}, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return domain.Article{}, err
	}
	if old.ID != "" && old.Payload == "" {
		if err = w.db.UpgradePayload(ctx, w.config.WorkspaceID, id, hash, string(raw)); err != nil {
			return domain.Article{}, err
		}
	}
	op, err := w.db.Reserve(ctx, store.Operation{ID: id, WorkspaceID: w.config.WorkspaceID,
		MessageID: payload.Article.ID, PayloadHash: hash, Payload: string(raw),
		SourceIDs: strings.Join(payload.Article.SourceIDs, " ")})
	if err != nil {
		return domain.Article{}, fmt.Errorf("keep decision draft: %w", err)
	}
	if op.PayloadHash != hash {
		return domain.Article{}, ErrConflict
	}
	return w.executeOperation(ctx, op)
}

func sameArticle(a, b domain.Article) bool {
	return a.ID == b.ID && a.Subject == b.Subject && a.Author == b.Author && a.Group == b.Group &&
		a.Body == b.Body && a.Origin == b.Origin && slices.Equal(a.SourceIDs, b.SourceIDs) &&
		slices.Equal(a.References, b.References) && slices.Equal(a.Attachments, b.Attachments) && a.MediaWarning == b.MediaWarning &&
		slices.EqualFunc(a.Sources, b.Sources, func(left, right domain.Message) bool {
			if !left.Time.Equal(right.Time) {
				return false
			}
			left.Time, right.Time = time.Time{}, time.Time{}
			return left == right
		})
}

func canonicalAttachments(refs []domain.MediaRef) ([]domain.MediaRef, error) {
	if len(refs) > domain.MaxAttachments {
		return nil, errors.New("too many attachments")
	}
	result := append([]domain.MediaRef(nil), refs...)
	sort.Slice(result, func(i, j int) bool { return result[i].AssetID < result[j].AssetID })
	for i, ref := range result {
		if err := domain.ValidateMediaRef(ref); err != nil {
			return nil, err
		}
		if i > 0 && result[i-1].AssetID == ref.AssetID {
			return nil, errors.New("duplicate attachment")
		}
	}
	return result, nil
}

func withAttachmentHash(hash string, refs []domain.MediaRef) string {
	if len(refs) == 0 {
		return hash
	}
	raw, _ := json.Marshal(refs)
	return store.PayloadHash(hash, "attachments-v1", string(raw))
}

func (w *Workspace) executeOperation(ctx context.Context, op store.Operation) (domain.Article, error) {
	var payload pendingArticle
	if err := json.Unmarshal([]byte(op.Payload), &payload); err != nil {
		return domain.Article{}, fmt.Errorf("saved draft needs a manual retry: %w", err)
	}
	a := payload.Article
	if a.ID != op.MessageID {
		return domain.Article{}, errors.New("saved draft identity does not match its operation")
	}
	if op.State == store.StateSaved {
		return a, nil
	}
	queued := func(cause error) (domain.Article, error) {
		w.mu.Lock()
		w.nntpOnline = false
		w.notifyLocked()
		w.mu.Unlock()
		return a, &QueuedError{OperationID: op.ID, Cause: cause}
	}
	// Verify first, even on a retry after a crash in StatePosting. Never use a
	// failing lookup as evidence that the original POST was not accepted.
	confirmed, err := w.news.Article(ctx, a.ID)
	if err != nil && !errors.Is(err, wire.ErrArticleNotFound) {
		return queued(err)
	}
	if errors.Is(err, wire.ErrArticleNotFound) {
		if payload.TicketID != "" && !w.validTicket(payload.TicketID) {
			if e := w.db.Transition(ctx, op.WorkspaceID, op.ID, store.StateFailed); e != nil {
				return domain.Article{}, e
			}
			return domain.Article{}, errors.New("handoff ended before the reply was saved")
		}
		if err = w.db.Transition(ctx, op.WorkspaceID, op.ID, store.StatePosting); err != nil {
			return queued(err)
		}
		if postErr := w.news.Post(ctx, a); postErr != nil {
			// Preserve uncertainty even when the request deadline has expired.
			local, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			err = w.db.Transition(local, op.WorkspaceID, op.ID, store.StateUncertain)
			cancel()
			if err != nil {
				return queued(err)
			}
			confirmed, err = w.news.Article(ctx, a.ID)
			if err != nil {
				var response *textproto.Error
				if errors.Is(err, wire.ErrArticleNotFound) && errors.As(postErr, &response) && response.Code == 441 {
					if err = w.db.Transition(ctx, op.WorkspaceID, op.ID, store.StateFailed); err != nil {
						return queued(err)
					}
					return domain.Article{}, fmt.Errorf("archive rejected the decision: %w", postErr)
				}
				return queued(postErr)
			}
		} else {
			confirmed = a // The server's 240 acknowledgement confirms storage.
		}
	}
	if !sameArticle(a, confirmed) {
		if err = w.db.Transition(ctx, op.WorkspaceID, op.ID, store.StateFailed); err != nil {
			return domain.Article{}, err
		}
		return domain.Article{}, fmt.Errorf("%w: the archive contains different content for this Message-ID", ErrConflict)
	}
	if err = w.cacheConfirmed(confirmed, payload.TicketID); err != nil {
		return a, &QueuedError{OperationID: op.ID, Cause: err}
	}
	if err = w.db.Complete(ctx, op.WorkspaceID, op.ID, payload.Announcement, payload.Origin); err != nil {
		return a, &QueuedError{OperationID: op.ID, Cause: err}
	}
	w.deliverPending(ctx)
	return confirmed, nil
}

func (w *Workspace) cacheConfirmed(a domain.Article, ticket string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.data
	next.Articles = append([]domain.Article(nil), w.data.Articles...)
	at := slices.IndexFunc(next.Articles, func(old domain.Article) bool { return old.ID == a.ID })
	if at < 0 {
		next.Articles = append(next.Articles, a)
	} else {
		next.Articles[at] = a
	}
	if ticket != "" {
		next.Handoffs = append([]domain.Handoff(nil), w.data.Handoffs...)
		for i, h := range next.Handoffs {
			if h.ID == ticket && h.Status != "revoked" {
				next.Handoffs[i].Status = "replied"
			}
		}
	}
	if err := w.saveArchiveLocked(context.Background(), []domain.Article{a}, w.data.Archive); err != nil {
		return err
	}
	if ticket != "" {
		if err := w.saveCache(next); err != nil {
			w.data.Articles = next.Articles // the article itself is stored
			return err
		}
	}
	w.data, w.nntpOnline = next, true
	w.notifyLocked()
	return nil
}

func (w *Workspace) validTicket(ticket string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, h := range w.data.Handoffs {
		if h.ID == ticket {
			return h.Status != "revoked" && time.Since(h.Time) < 24*time.Hour
		}
	}
	return false
}

func (w *Workspace) recoverPending(ctx context.Context) {
	ops, err := w.db.Pending(ctx, w.config.WorkspaceID, 512)
	if err != nil {
		w.setNotice("Could not read queued decisions: " + err.Error())
		return
	}
	for _, op := range ops {
		if op.Payload == "" {
			if a, err := w.news.Article(ctx, op.MessageID); err == nil {
				if _, err = w.restoreLegacy(ctx, op, a, ""); err == nil {
					continue
				}
			}
			w.setNotice("An older pending decision needs its original article. Open recovery details in the browser.")
			continue
		}
		if _, err = w.executeOperation(ctx, op); err != nil {
			w.setNotice(err.Error())
			break
		}
	}
}

func (w *Workspace) setNotice(text string) {
	w.mu.Lock()
	w.notice = text
	w.notifyLocked()
	w.mu.Unlock()
}

func announcementText(text string) string {
	text = strings.NewReplacer("\t", " ", "\n", " / ").Replace(text)
	if len(text) > 350 {
		text = text[:347]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
		text += "..."
	}
	return text
}

func (w *Workspace) deliverPending(ctx context.Context) {
	deliveries, err := w.db.PendingDeliveries(ctx, w.config.WorkspaceID, 512)
	if err != nil {
		w.setNotice("Could not read pending announcements: " + err.Error())
		return
	}
	for _, d := range deliveries {
		operation, err := w.db.Get(ctx, d.WorkspaceID, d.OperationID)
		if err != nil {
			w.setNotice("The pending announcement's decision could not be read.")
			return
		}
		var payload pendingArticle
		_ = json.Unmarshal([]byte(operation.Payload), &payload)
		if payload.TicketID != "" && !w.validTicket(payload.TicketID) {
			if err = w.db.TransitionDelivery(ctx, d.ID, "cancelled"); err != nil {
				w.setNotice("Could not stop the revoked handoff's announcement.")
				return
			}
			continue
		}
		text := announcementText(d.Text)
		request := strings.TrimSuffix(strings.TrimPrefix(domain.ArticleID("announcement", d.WorkspaceID, d.OperationID), "<"), "@spindle.local>")
		w.mu.Lock()
		c, online := w.irc, w.ircOnline
		w.mu.Unlock()
		receipt, receiptErr := w.db.ChatReceipt(ctx, w.config.WorkspaceID, receiptNetwork(w.config), request)
		acknowledged := receiptErr == nil && receipt.Text == text
		if receiptErr != nil && !errors.Is(receiptErr, store.ErrNotFound) {
			w.setNotice("Could not read the announcement receipt ledger.")
			return
		}
		if !acknowledged {
			if !online || c == nil {
				return // Pending count stays visible independently of archive status.
			}
			sendCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			_, err = c.Send(sendCtx, text, d.Origin, request)
			cancel()
			if err != nil {
				return
			}
		}
		if err = w.db.TransitionDelivery(ctx, d.ID, "sent"); err != nil {
			w.setNotice("Announcement delivered; its local receipt could not be saved.")
			return
		}
	}
}

func (w *Workspace) updatePending() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ops, err := w.db.Outstanding(ctx, w.config.WorkspaceID, 512)
	if err != nil {
		w.setNotice("Could not read the local decision queue.")
		return
	}
	deliveries, err := w.db.PendingDeliveries(ctx, w.config.WorkspaceID, 512)
	if err != nil {
		w.setNotice("Could not read pending announcements.")
		return
	}
	pending := make([]PendingOperation, 0, len(ops))
	for _, op := range ops {
		var p pendingArticle
		_ = json.Unmarshal([]byte(op.Payload), &p)
		pending = append(pending, PendingOperation{ID: op.ID, MessageID: op.MessageID, Subject: p.Article.Subject, State: op.State, NeedsOriginal: op.Payload == ""})
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !reflect.DeepEqual(w.pending, pending) || w.pendingDeliveries != len(deliveries) {
		w.pending, w.pendingDeliveries = pending, len(deliveries)
		w.notifyLocked()
	}
}
