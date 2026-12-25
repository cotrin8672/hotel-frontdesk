-- name: CurrentDocumentSettings :one
SELECT * FROM document_settings ORDER BY id DESC LIMIT 1;

-- name: AddDocumentSettings :one
INSERT INTO document_settings (
    enabled, facility_name, issuer_name, address, phone, invoice, registration_no,
    registration_from, registration_until, tax_categories, rounding, honorific,
    receipt_note, receipt_prefix, certificate_prefix, certificate_text, design,
    issue_role, void_role, created_by
) VALUES (
    sqlc.arg(enabled)::boolean, sqlc.arg(facility_name)::text, sqlc.arg(issuer_name)::text,
    sqlc.arg(address)::text, sqlc.arg(phone)::text, sqlc.arg(invoice)::boolean,
    sqlc.arg(registration_no)::text, sqlc.narg(registration_from)::date,
    sqlc.narg(registration_until)::date, sqlc.arg(tax_categories)::jsonb,
    sqlc.arg(rounding)::text, sqlc.arg(honorific)::text, sqlc.arg(receipt_note)::text,
    sqlc.arg(receipt_prefix)::text, sqlc.arg(certificate_prefix)::text,
    sqlc.arg(certificate_text)::text, sqlc.arg(design)::text, sqlc.arg(issue_role)::text,
    sqlc.arg(void_role)::text, sqlc.narg(created_by)::bigint
) RETURNING *;

-- name: NextDocumentNumber :one
INSERT INTO document_counters (kind, year, last)
VALUES (sqlc.arg(kind)::text, sqlc.arg(year)::int, 1)
ON CONFLICT (kind, year) DO UPDATE SET last = document_counters.last + 1
RETURNING last;

-- name: GetPayment :one
SELECT id, amount, paid_on, (confirmed_at IS NOT NULL)::boolean AS confirmed,
       (voided_at IS NOT NULL)::boolean AS voided
FROM payments
WHERE id = sqlc.arg(id)::bigint AND reservation_id = sqlc.arg(reservation_id)::uuid;

-- name: GetGuest :one
SELECT g.id, g.name
FROM reservation_guests g
JOIN reservation_rooms rr ON rr.id = g.reservation_room_id
WHERE g.id = sqlc.arg(id)::bigint AND rr.reservation_id = sqlc.arg(reservation_id)::uuid;

-- name: AddDocument :one
INSERT INTO documents (
    kind, number, reservation_id, payment_id, guest_id, recipient, settings_id,
    data, pdf, issued_by, replaces_id
) VALUES (
    sqlc.arg(kind)::text, sqlc.arg(number)::text, sqlc.arg(reservation_id)::uuid,
    sqlc.narg(payment_id)::bigint, sqlc.narg(guest_id)::bigint, sqlc.arg(recipient)::text,
    sqlc.arg(settings_id)::bigint, sqlc.arg(data)::jsonb, sqlc.arg(pdf)::bytea,
    sqlc.arg(issued_by)::bigint, sqlc.narg(replaces_id)::bigint
) RETURNING id;

-- name: ActiveDocument :one
SELECT id, number, recipient, data
FROM documents
WHERE kind = sqlc.arg(kind)::text
  AND COALESCE(payment_id, guest_id) = sqlc.arg(target)::bigint
  AND voided_at IS NULL;

-- name: ListDocuments :many
SELECT d.id, d.kind, d.number, d.payment_id, d.guest_id, d.recipient, d.issued_at,
       s.login_id AS staff, (d.voided_at IS NOT NULL)::boolean AS voided,
       d.void_reason, d.replaces_id
FROM documents d
JOIN staff s ON s.id = d.issued_by
WHERE d.reservation_id = sqlc.arg(reservation_id)::uuid
ORDER BY d.id;

-- name: DocumentPDF :one
SELECT number, pdf FROM documents WHERE id = sqlc.arg(id)::bigint;

-- name: LastVoidedDocument :one
SELECT id
FROM documents
WHERE kind = sqlc.arg(kind)::text
  AND COALESCE(payment_id, guest_id) = sqlc.arg(target)::bigint
  AND voided_at IS NOT NULL
ORDER BY id DESC
LIMIT 1;

-- name: VoidDocument :execrows
UPDATE documents
SET voided_by = sqlc.arg(actor)::bigint, voided_at = now(), void_reason = sqlc.arg(reason)::text
WHERE id = sqlc.arg(id)::bigint
  AND reservation_id = sqlc.arg(reservation_id)::uuid
  AND voided_at IS NULL;

-- name: ActiveReceiptNumber :one
SELECT number FROM documents WHERE payment_id = sqlc.arg(payment_id)::bigint AND voided_at IS NULL;
