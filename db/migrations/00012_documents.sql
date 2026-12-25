-- +goose Up
-- 帳票設定は追記のみ。最新行が現在の設定で、発行済み帳票は発行時の行を参照する。
CREATE TABLE document_settings (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    enabled boolean NOT NULL DEFAULT false,
    facility_name varchar(100) NOT NULL DEFAULT '',
    issuer_name varchar(100) NOT NULL DEFAULT '',
    address varchar(200) NOT NULL DEFAULT '',
    phone varchar(40) NOT NULL DEFAULT '',
    invoice boolean NOT NULL DEFAULT false,
    registration_no varchar(14) NOT NULL DEFAULT ''
        CHECK (registration_no = '' OR registration_no ~ '^T[0-9]{13}$'),
    registration_from date,
    registration_until date,
    CHECK (registration_from < registration_until),
    tax_categories jsonb NOT NULL DEFAULT '[]',
    rounding text NOT NULL DEFAULT 'floor' CHECK (rounding IN ('floor', 'round', 'ceil')),
    honorific varchar(10) NOT NULL DEFAULT '様',
    receipt_note varchar(100) NOT NULL DEFAULT '宿泊代として',
    receipt_prefix varchar(10) NOT NULL DEFAULT 'R',
    certificate_prefix varchar(10) NOT NULL DEFAULT 'C',
    certificate_text varchar(500) NOT NULL DEFAULT '上記の方が当施設に宿泊されたことを証明します。',
    design text NOT NULL DEFAULT 'classic' CHECK (design IN ('classic', 'japanese', 'contemporary')),
    issue_role text NOT NULL DEFAULT 'staff' CHECK (issue_role IN ('staff', 'admin')),
    void_role text NOT NULL DEFAULT 'admin' CHECK (void_role IN ('staff', 'admin')),
    created_by bigint REFERENCES staff,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (receipt_prefix <> certificate_prefix),
    CHECK (NOT enabled OR (issuer_name <> '' AND address <> '' AND facility_name <> '')),
    CHECK (NOT (enabled AND invoice) OR (registration_no <> '' AND jsonb_array_length(tax_categories) > 0))
);
INSERT INTO document_settings (tax_categories)
VALUES ('[{"name":"宿泊・サービス","rate":10,"reduced":false},{"name":"飲食料品（軽減税率）","rate":8,"reduced":true},{"name":"対象外（宿泊税など）","rate":null,"reduced":false}]');

CREATE TABLE document_counters (
    kind text NOT NULL CHECK (kind IN ('receipt', 'certificate')),
    year integer NOT NULL,
    last integer NOT NULL CHECK (last > 0),
    PRIMARY KEY (kind, year)
);

CREATE TABLE documents (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('receipt', 'certificate')),
    number varchar(40) NOT NULL UNIQUE,
    reservation_id uuid NOT NULL REFERENCES reservations,
    payment_id bigint REFERENCES payments,
    guest_id bigint REFERENCES reservation_guests,
    recipient varchar(100) NOT NULL CHECK (btrim(recipient) <> ''),
    settings_id bigint NOT NULL REFERENCES document_settings,
    data jsonb NOT NULL,
    pdf bytea NOT NULL CHECK (length(pdf) > 0),
    issued_by bigint NOT NULL REFERENCES staff,
    issued_at timestamptz NOT NULL DEFAULT now(),
    voided_by bigint REFERENCES staff,
    voided_at timestamptz,
    void_reason varchar(200) NOT NULL DEFAULT '',
    replaces_id bigint REFERENCES documents,
    CHECK ((kind = 'receipt') = (payment_id IS NOT NULL)),
    CHECK ((kind = 'certificate') = (guest_id IS NOT NULL)),
    CHECK ((voided_at IS NULL) = (voided_by IS NULL))
);
CREATE UNIQUE INDEX documents_active_payment ON documents (payment_id) WHERE voided_at IS NULL;
CREATE UNIQUE INDEX documents_active_guest ON documents (guest_id) WHERE voided_at IS NULL;
CREATE INDEX documents_reservation ON documents (reservation_id, id);

-- +goose Down
LOCK TABLE documents IN SHARE ROW EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM documents) THEN
        RAISE EXCEPTION 'documents exist; cannot roll back';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE documents;
DROP TABLE document_counters;
DROP TABLE document_settings;
