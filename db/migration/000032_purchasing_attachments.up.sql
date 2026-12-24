CREATE TABLE purchasing_attachments (
    id UUID PRIMARY KEY,
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    owner_type VARCHAR(24) NOT NULL CHECK (owner_type IN ('GOODS_RECEIPT','SUPPLIER_INVOICE')),
    owner_id UUID NOT NULL,
    object_key VARCHAR(500) NOT NULL UNIQUE,
    file_name VARCHAR(255) NOT NULL,
    content_type VARCHAR(100) NOT NULL DEFAULT 'image/webp' CHECK (content_type = 'image/webp'),
    size_bytes BIGINT NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 10485760),
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (store_id, created_by) REFERENCES users(store_id, id)
);

CREATE INDEX idx_purchasing_attachments_owner
    ON purchasing_attachments(store_id, owner_type, owner_id, created_at DESC);
