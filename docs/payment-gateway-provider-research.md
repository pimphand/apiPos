# Payment gateway provider research

**Checked:** 2026-12-21. This note uses provider-owned documentation and is intended to inform the POS integration plan.

## Provider facts

### Midtrans (first implementation)

- Midtrans Snap's backend flow creates a transaction token with the server key, then the frontend opens Snap for the customer. The documented sandbox and production endpoints are `https://app.sandbox.midtrans.com/snap/v1/transactions` and `https://app.midtrans.com/snap/v1/transactions`. [Snap integration guide](https://docs.midtrans.com/docs/snap-snap-integration-guide), [backend API reference](https://docs.midtrans.com/reference/backend-integration)
- Keep the Server Key on the backend. Verify notification `signature_key` using `SHA512(order_id + status_code + gross_amount + SignatureSecretKey)`; the current docs distinguish Signature Secret Key from Server Key. Confirm successful payment with `status_code=200`, `fraud_status=ACCEPT` when present, and transaction status `settlement` or `capture`. [Access keys](https://docs.midtrans.com/docs/access-keys), [notification handling](https://docs.midtrans.com/reference/handle-notifications)
- Notifications can be duplicated or delayed. Midtrans recommends idempotent notification handling and checking transaction status through its Status API when a notification is late. [Notification handling](https://docs.midtrans.com/reference/handle-notifications)
- The newer SNAP-based Core API documents `Idempotency-Key`; treat this as provider-specific capability, not a common requirement for every Midtrans API variant. [Core API SNAP overview](https://docs.midtrans.com/reference/core-api-snap-open-api-overview)
- Sandbox and production use different credentials; Midtrans documents sandbox simulation for non-real transactions. [Sandbox testing](https://docs.midtrans.com/docs/testing-payment-on-sandbox), [API keys](https://docs.midtrans.com/docs/access-keys)

### Xendit (future adapter)

- The current Payments API uses `POST /v3/payment_requests`; responses can require a customer next action, and the final payment result is delivered asynchronously through a webhook. [Payments API overview](https://docs.xendit.co/docs/payments-via-api-overview), [create payment request](https://docs.xendit.co/v1-api/apidocs/create-payment-request)
- Authenticate webhooks using the `x-callback-token` header and deduplicate using provider IDs such as `payment_id` and `capture_id`. Webhooks can be resent when acknowledgement fails. [Webhook handling](https://docs.xendit.co/v1/docs/handling-webhooks)
- Xendit separates Test Mode and Live Mode API keys and requires payment channels to be enabled for live usage. [Integration setup](https://docs.xendit.co/docs/payments-integration-setup)

### DOKU (future adapter)

- DOKU Checkout creates a hosted checkout URL through a backend request. Sandbox and production endpoints are `https://api-sandbox.doku.com/checkout/v1/payment` and `https://api.doku.com/checkout/v1/payment`. [DOKU Checkout](https://developers.doku.com/accept-payments/doku-checkout), [backend integration](https://developers.doku.com/accept-payments/doku-checkout/integration-guide/backend-integration)
- Checkout requests use `Client-Id`, a merchant-generated unique `Request-Id`, `Request-Timestamp`, and `Signature`. DOKU documents Request-Id as the duplicate-request protection/idempotency key; retries should reuse the same ID and request body. [Backend integration](https://developers.doku.com/accept-payments/doku-checkout/integration-guide/backend-integration), [idempotency request](https://developers.doku.com/get-started-with-doku-api/idempotency-request)
- DOKU requires signature verification on notifications. Signature construction varies by API family: SNAP notifications use `X-SIGNATURE` with HMAC-SHA512, while non-SNAP notification examples use a different HMAC-SHA256 signature format. Keep this logic inside the DOKU adapter. [SNAP signature component](https://developers.doku.com/get-started-with-doku-api/signature-component/snap), [SNAP notifications](https://developers.doku.com/get-started-with-doku-api/notification/http-notification-sample-for-snap), [non-SNAP notifications](https://developers.doku.com/get-started-with-doku-api/notification/http-notification-sample-non-snap)
- DOKU credentials are Client ID and Secret Key; the docs say to keep production credentials confidential. [Credential setup](https://developers.doku.com/get-started-with-doku-api/retrieve-payment-credential)

## Design implications

- Normalize only the POS-facing lifecycle: create checkout, return customer next-action data, verify/normalize provider callbacks, and optionally query status for reconciliation. Provider-specific headers, payloads, signatures, and status strings stay inside each adapter.
- Use a stable internal payment-attempt ID/order reference and unique constraints so retries and repeated webhook deliveries cannot create duplicate payments. Provider-side idempotency is an additional safeguard where supported.
- Treat the browser return/redirect as UX only. Change a sale to paid only after a verified provider notification or a server-to-server status lookup confirms the expected amount, currency, and internal sale reference.
- For Midtrans v1 Snap, configure the hosted Snap checkout and store the returned token/redirect URL with a pending attempt. Never expose Server Key or Signature Secret Key to the frontend.
- Keep provider credentials and sandbox/production mode separate. Since this POS is multi-tenant, the preferred default is a per-store provider selection and per-store credentials; if the business owns a single marketplace account, make the choice explicitly system-wide instead.

