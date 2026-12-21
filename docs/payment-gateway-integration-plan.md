# Payment gateway integration plan

## Goal

Add an online payment flow that can support multiple providers behind one POS payment lifecycle. Each store can configure provider accounts and select one active provider. Implement Midtrans first; keep Xendit and DOKU as future adapters.

Assumption: provider credentials and the active-provider choice belong to each store. This matches the existing store-level tenancy model. Cash and payments confirmed manually at the counter keep their current flow.

## Current state

- `PaymentService.CreatePayment` records a method, amount, and reference. It does not contact a provider.
- `SaleService.CreateSale` can create a payment and mark a sale `PAID` in the checkout transaction. Gateway payments must use a pending flow instead.
- The public self-order payment route does not initiate payment; it currently requires staff confirmation.
- Store settings cover tax, receipts, and self-order. They have no provider configuration or credential storage.

## Design

### Provider boundary

Add `internal/payment/gateway` with a small provider registry keyed by stable IDs: `MIDTRANS`, `XENDIT`, `DOKU`. Implement only the Midtrans adapter initially. Keep provider request formats, status names, and signature verification inside each adapter.

The shared contract should cover only the current lifecycle:

1. Create a checkout from a server-loaded sale amount and internal payment-attempt ID.
2. Return customer next-action data such as a checkout URL or token.
3. Verify and normalize a provider notification.
4. Query provider status when a callback or browser return needs server-side confirmation.

For Midtrans, use Snap: the backend creates the transaction token with the Server Key; the frontend opens Snap using the public Client Key. Keep the Server Key and Signature Secret Key server-side. Midtrans documents the backend token flow and separate notification signature secret in its [Snap guide](https://docs.midtrans.com/docs/snap-snap-integration-guide) and [Access Keys guide](https://docs.midtrans.com/docs/access-keys).

### Persistence

Add a `payment_attempts` table for provider transactions, separate from `payments`, which should continue to mean money received. Store:

- `id`, `store_id`, `sale_id`, `provider`, `environment`
- internal order/reference ID, provider transaction ID, current status
- expected amount/currency and expiry
- checkout token/URL if needed, with sensitive fields omitted from API responses
- timestamps and provider response fields needed for reconciliation

Use a unique provider-order reference and a transaction when finalizing an attempt. A repeated success notification must not create another `payments` row or post accounting twice. Retain the provider on each attempt so switching the active provider does not break pending checkouts.

Add one provider-account row per `(store_id, provider)` with environment, enabled state, and encrypted credentials. Enforce at most one active provider per store with a partial unique index. Do not put secrets in the existing `store_settings` response.

Encrypt credentials at rest using a dedicated `PAYMENT_CREDENTIALS_ENCRYPTION_KEY` or a managed secret store. Never log or return Server Keys or notification secrets. Return only provider ID, environment, configured/active flags, and masked credential hints.

### API and checkout flow

- Add settings endpoints to list supported providers, save a provider account, and activate one configured provider. Restrict credential changes and activation to the store admin; audit changes without logging credential values.
- Add an authenticated checkout-initiation endpoint for POS sales and a token-authorized checkout-initiation endpoint for public self-orders. The server loads the sale and amount; clients cannot choose amount, store, or provider transaction ID.
- Create the sale as `PENDING`, then create a payment attempt and ask the active adapter to create checkout. Return only the customer-facing next action.
- Add public provider notification endpoints, starting with `/api/v1/payment-gateways/midtrans/notifications`. Resolve the local attempt from its internal order reference, verify the notification, and check amount, currency, merchant/order reference, and allowed status before finalizing.
- Treat browser return as a display/polling signal only. Do not mark a sale paid from a redirect or client-submitted reference. Only a verified notification or server-to-server status check can finalize it.
- Finalization must atomically update the attempt, create one `payments` row, mark the sale `PAID`, and perform the existing accounting/realtime actions. Failure, expiry, and cancellation must leave the sale unpaid and use the current stock-release/expiry behavior where applicable.

Midtrans notification signatures use the provider's `signature_key`; Midtrans also recommends authenticating payment status before taking financial action. See [HTTP notifications](https://docs.midtrans.com/docs/https-notification-webhooks). The frontend callback is not trusted as proof of payment.

### Settings UI

Add a Payment Gateway card to the existing Settings page:

- Provider selector shows Midtrans as available now; Xendit and DOKU can be represented as unavailable until their adapters ship.
- Configure Sandbox/Production credentials per provider.
- Show masked credentials and configuration state; never refill secret inputs from GET responses.
- Allow activating exactly one configured provider.
- Display the active provider and environment so staff can tell which checkout route is in use.

Later adapters fit the same boundary: Xendit Payment Requests v3 with authenticated webhooks, and DOKU Checkout with request/notification signatures. Their verification formats differ, so each adapter owns its signature handling: [Xendit Payment Requests](https://docs.xendit.co/v1/docs/payments-via-api-overview), [Xendit webhooks](https://docs.xendit.co/v1/docs/handling-webhooks), [DOKU Checkout](https://developers.doku.com/accept-payments/doku-checkout), and [DOKU notifications](https://developers.doku.com/get-started-with-doku-api/notification).

## Implementation phases

1. **Data and configuration:** add payment-attempt/provider-account models, migrations, encrypted credential storage, store-scoped repository methods, and dedicated permissions.
2. **Midtrans adapter:** implement sandbox/production Snap token creation, notification verification, status lookup, and normalized status mapping.
3. **Payment lifecycle:** add checkout initiation and notification handlers; make finalization idempotent and transactional; preserve existing cash/manual payment behavior.
4. **Settings and checkout UI:** add provider configuration/selection and use the returned Snap token for online checkout. Update public self-order so customers can initiate Midtrans checkout instead of submitting a manual reference.
5. **Docs and verification:** update protobuf, generated gateway/OpenAPI, Swagger, translations, and setup docs. Test signatures/status mapping, duplicate and out-of-order notifications, amount/store mismatch, expiry, provider switching with pending attempts, and a Midtrans Sandbox checkout.

## Acceptance criteria

- A store can save Midtrans Sandbox credentials and activate Midtrans without exposing secrets to the browser.
- A non-cash gateway checkout stays pending until verified provider confirmation.
- Duplicate callbacks cannot duplicate payment, stock, accounting, or realtime side effects.
- A store cannot create or view another store's provider configuration or attempts.
- Switching the active provider affects new attempts only; existing attempts continue to use the provider recorded at creation.
- Adding Xendit or DOKU later requires an adapter and provider settings, without changing sale/payment business rules.
