CREATE TABLE orders (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    total_price BIGINT NOT NULL CHECK (total_price > 0),
    status      TEXT NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    created_at  TIMESTAMPTZ NOT NULL
);

CREATE TABLE order_items (
    order_id BIGINT NOT NULL REFERENCES orders (id),
    position INTEGER NOT NULL CHECK (position >= 0),
    name     TEXT NOT NULL CHECK (name <> ''),
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    price    BIGINT NOT NULL CHECK (price > 0),

    PRIMARY KEY (order_id, position)
);

CREATE TABLE order_status_history (
    order_id   BIGINT NOT NULL REFERENCES orders (id),
    sequence   INTEGER NOT NULL CHECK (sequence >= 0),
    changed_at TIMESTAMPTZ NOT NULL,
    status     TEXT NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),

    PRIMARY KEY (order_id, sequence)
);
