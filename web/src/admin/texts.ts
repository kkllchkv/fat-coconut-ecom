// Раздел администратора только на английском.
export const a = {
  title: 'Admin', orders: 'Orders', stuck: 'Stuck payments', products: 'Products', promos: 'Promo codes', reconciliation: 'Reconciliation', letters: 'Letters', deliveries: 'Deliveries',
  loading: 'Loading…', retry: 'Try again', save: 'Save', edit: 'Edit', discard: 'Discard', cancel: 'Cancel', none: '–', all: 'All',
  yes: 'Yes', no: 'No',
  order: {
    id: 'Order', customer: 'Customer', status: 'Status', created: 'Created', amount: 'Total', refunded: 'Refunded', empty: 'No orders match these filters',
    search: 'Order or customer number', sort: 'Sort', from: 'From', to: 'To', export: 'Export CSV', previous: 'Previous', next: 'Next',
    range: (first: number, last: number, total: number) => `${first}–${last} of ${total}`, notFound: 'No such order', back: 'All orders',
    gift: (size: number) => `Gift box for ${size}`, message: 'Card', discount: 'Discount', box: 'Box',
  },
  sorts: { newest: 'Newest first', oldest: 'Oldest first', amount_desc: 'Highest total', amount_asc: 'Lowest total' },
  status: {
    PENDING_PAYMENT: 'Awaiting payment', PAID: 'Paid', PAYMENT_FAILED: 'Payment failed',
    CANCELLED: 'Cancelled', PARTIALLY_REFUNDED: 'Partially refunded', REFUNDED: 'Refunded',
  },
  payment: {
    title: 'Payment', none: 'No payment for this order yet', attempts: 'Attempts', number: 'No.', session: 'Gateway session', captured: 'Captured', reason: 'Reason', updated: 'Updated',
    ledger: 'Ledger', account: 'Account', operation: 'Operation', refunds: 'Refunds', kind: 'Kind',
    refund: 'Refund', refundTitle: 'Refund the customer', refundAmount: (max: string) => `Amount in rubles, up to ${max}`, refundConfirm: 'Send refund', refundSent: 'Refund sent to the gateway',
    recheck: 'Ask the gateway', rechecked: 'The gateway has been asked. The result will appear here',
    review: 'Needs review', mismatch: (captured: string, amount: string) => `The bank captured ${captured} instead of ${amount}.`,
    accept: 'Accept as paid', giveBack: 'Refund and close', resolved: 'Done',
    acceptText: 'The order becomes paid with the captured amount. This cannot be undone.', giveBackText: 'The captured amount goes back to the customer and the order closes. This cannot be undone.',
  },
  reason: {
    processing_too_long: 'The bank is processing for too long', gateway_silent: 'The gateway does not answer', amount_mismatch: 'Wrong amount captured',
    refund_too_long: 'The refund takes too long', refund_failed: 'The refund failed',
  } as Record<string, string>,
  stuckEmpty: 'Nothing is stuck', since: 'Since', open: 'Open order',
  product: {
    name: 'Product', price: 'Price, ₽', stock: 'In stock', saved: (name: string) => `${name} saved`,
    conflict: (price: string, stock: number) => `Someone else has changed this product. It is now ${price}, ${stock} in stock. The values you changed are still in the fields: save them again or discard.`,
    badPrice: 'Enter a price from 1 ruble', badStock: 'Enter a whole number, 0 or more', shortage: 'Not enough stock left',
  },
  promo: {
    code: 'Code', discount: 'Discount', minimum: 'Minimum order', used: 'Used', once: 'Once per customer', ends: 'Ends', create: 'New promo code', add: 'Create', stop: 'Stop',
    stopped: (code: string) => `${code} stopped`, created: (code: string) => `${code} created`, percent: 'Percent', fixed: 'Fixed amount, ₽', type: 'Discount type', value: 'Value',
    maxUses: 'Maximum uses, empty for unlimited', minAmount: 'Minimum order, ₽', endsAt: 'Ends at, empty for never',
  },
  recon: {
    run: 'Compare with the gateway', hint: 'Compares payments and refunds in the shop with the gateway register. Without dates it covers the last 24 hours.',
    empty: 'No reports yet', checked: (n: number) => `${n} operations checked`, clean: 'No discrepancies', found: (n: number) => `Discrepancies: ${n}`,
    type: 'Problem', shop: 'Shop', gateway: 'Gateway',
    types: { missing_in_shop: 'Missing in the shop', missing_in_gateway: 'Missing in the gateway', amount_mismatch: 'Different amounts', status_mismatch: 'Different statuses' },
  },
  letter: {
    title: 'Letter', to: 'To', error: 'Last error', empty: 'No letters', retry: 'Send again', retried: 'The letter is back in the queue', more: 'Show more',
    kind: { password_reset: 'Password reset', payment_succeeded: 'Payment received', payment_refunded: 'Refund', delivery_started: 'Courier set off', delivery_completed: 'Delivered', delivery_failed: 'Not delivered' },
    status: { PENDING: 'Waiting', SENT: 'Sent', FAILED: 'Failed', EXPIRED: 'Expired' },
  },
  delivery: {
    slot: 'Slot starts', address: 'Address', courier: 'Courier', signal: 'Last signal', failures: 'Failed visits', onlyLate: 'Only late', late: 'late', empty: 'No deliveries match these filters',
    release: 'Take from courier', released: 'Another courier can take the delivery now',
    status: {
      AWAITING_SLOT: 'No time chosen', SCHEDULED: 'Waiting for a courier', ASSIGNED: 'Courier assigned', ON_THE_WAY: 'On the way', DELIVERED: 'Delivered', CANCELLED: 'Cancelled',
    },
  },
  errors: {
    delivery_not_releasable: 'No courier has this delivery any more',
    product_changed: 'Someone else has changed this product', promo_code_exists: 'This code already exists', letter_not_failed: 'This letter has already been sent or queued', refund_exceeds_paid: 'This is more than can be refunded',
    nothing_to_resolve: 'Already resolved', gateway_unavailable: 'The gateway does not answer', validation_error: 'Check the values and try again',
    forbidden: 'Admins only', network_error: 'No connection to the shop', out_of_stock: 'Not enough stock left',
  } as Record<string, string>,
  unknown: 'The shop does not answer. Try again in a minute',
}
