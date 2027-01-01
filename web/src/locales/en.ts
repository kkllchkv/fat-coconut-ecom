// Все тексты интерфейса. Компоненты берут их через useI18n. vi.ts повторяет этот список на вьетнамском.
export const en = {
  nav: { menu: 'Main menu', orders: 'Orders', gift: 'Gift box', cart: 'Cart', login: 'Sign in', logout: 'Sign out', admin: 'Admin', language: 'Language' },
  common: {
    loading: 'Loading…', retry: 'Try again', close: 'Close', cancel: 'Not now', undo: 'Undo',
    notFound: 'There is no such page', openCatalog: 'Browse drinks', total: 'Total',
  },
  auth: {
    login: 'Sign in', register: 'Create an account', email: 'Email', password: 'Password', passwordHint: 'At least 8 characters',
    signIn: 'Sign in', signUp: 'Create account', noAccount: 'No account yet?', haveAccount: 'Already have an account?',
    toRegister: 'Create one', toLogin: 'Sign in',
  },
  password: {
    forgot: 'Forgot your password?', send: 'Send me a link', back: 'Back to sign in', reset: 'Set a new password', new: 'New password', save: 'Save password',
    sent: (email: string) => `If ${email} has an account, we have sent it a link. The letter says how long the link works.`,
    expired: 'The link has already been used or has expired.', again: 'Get a new link', changed: 'Password changed. Sign in with the new one.',
  },
  catalog: {
    title: 'Fat coconut.', subtitle: 'Light taste.', loading: 'Loading drinks…',
    volume: (ml: number) => `${ml} ml`, soldOut: 'sold out', left: (n: number) => `${n} left`,
    details: (name: string) => `Details: ${name}`,
    add: 'Add to cart', addNamed: (name: string) => `Add to cart: ${name}`,
    quantity: (name: string) => `Quantity: ${name}`, less: 'Remove one', more: 'Add one',
  },
  review: {
    title: 'Reviews', empty: 'No reviews yet', rating: 'Your rating', stars: (n: number) => `${n} out of 5`, average: (n: string) => `Average rating ${n} out of 5,`,
    count: (n: number) => (n === 1 ? '1 review' : `${n} reviews`), text: 'Tell us how you liked it', photo: 'Drop a photo here or click to choose one',
    photoAlt: 'Photo from the review', photoRemove: 'Remove the photo', send: 'Post review', sending: 'Posting…', chooseRating: 'Choose a rating.',
    saved: 'Thank you for your review', remove: 'Delete review', removed: 'Review deleted', write: 'Write a review',
  },
  kind: { pure: 'Pure', fruit: 'With juice', sparkling: 'Sparkling', dessert: 'Dessert' },
  filters: {
    title: 'Filters', search: 'Find a drink', suggestions: 'Suggestions', kind: 'Type', inStock: 'In stock', price: 'Price',
    priceFrom: 'Price from', priceTo: 'Price to', sort: 'Sort by', reset: 'Reset filters',
    found: (n: number) => (n === 0 ? 'Nothing found' : n === 1 ? '1 drink' : `${n} drinks`),
  },
  sort: { '': 'Best match', price_asc: 'Lowest price', price_desc: 'Highest price', name: 'Name' },
  gift: {
    link: 'Make a gift box', title: 'Gift box', edit: 'Change the gift box', name: (n: number) => `Gift box for ${n}`,
    hint: 'Drag bottles into the box, or just click them.', shelf: 'Drinks', box: 'Box', size: 'Box size',
    sizeOption: (n: number, price: string) => `For ${n}, ${price}`, message: 'Card', slot: (n: number) => `Slot ${n}`,
    add: (name: string) => `Put in the box: ${name}`, noRoom: 'The box is full',
    removed: (name: string) => `Removed: ${name}`, shrunk: (n: number) => `Bottles that did not fit: ${n}`,
    left: (n: number) => `Bottles to add: ${n}`, tooMany: (n: number) => `The order already has ${n} gift boxes`,
    save: 'Save', saved: 'Gift box changed', added: 'Gift box added to the cart',
    instructions: 'Space picks up a bottle, arrow keys move it between slots, Space drops it, Escape cancels. Enter puts it in the first free slot.',
    lifted: (name: string) => `Picked up: ${name}`, outside: 'Outside the box', dropped: (place: string) => `Dropped. ${place}`, cancelled: 'Move cancelled',
  },
  promo: {
    label: 'Promo code', apply: 'Apply', without: 'Remove the code', applied: (code: string) => `Promo code ${code} applied.`,
    minAmount: (sum: string) => `This code works for orders from ${sum}.`,
    reason: {
      unknown: 'There is no such promo code.', expired: 'This promo code has expired.', exhausted: 'This promo code has already been used up.',
      already_used: 'You have already used this promo code.', min_amount: 'The order is too small for this promo code.',
    } as Record<string, string>,
  },
  cart: {
    title: 'Cart', empty: 'Your cart is empty', choose: 'Choose a drink', loading: 'Loading your cart…',
    product: 'Product', edit: 'Change', subtotal: 'Items', discount: 'Discount', removed: (name: string) => `Removed: ${name}`,
    priceChanged: (sum: string) => `Prices have changed. The order now costs ${sum}, please check your cart.`,
    shortage: (name: string, n: number) => `${name}: only ${n} left. Choose fewer bottles.`,
    remove: 'Remove', removeNamed: (name: string) => `Remove: ${name}`,
    checkout: 'Place order', checkoutLogin: 'Sign in and order', busy: 'Placing your order…',
  },
  orders: { title: 'Orders', empty: 'No orders yet', loading: 'Loading orders…', more: 'Show more' },
  status: {
    PENDING_PAYMENT: 'Awaiting payment', PAID: 'Paid', PAYMENT_FAILED: 'Not paid',
    CANCELLED: 'Cancelled', PARTIALLY_REFUNDED: 'Partly refunded', REFUNDED: 'Refunded',
  },
  order: {
    title: (id: string) => `Order ${id}`, notFound: 'There is no such order', mine: 'My orders', loading: 'Loading the order…',
    line: (name: string, n: number) => `${name} × ${n}`,
    paid: 'Thank you! We are packing your coconuts.', failed: 'The payment failed.', notCharged: 'You have not been charged.',
    again: 'Start a new order', payHint: 'If you have already paid, the status will update by itself.',
    pay: (sum: string) => `Pay ${sum}`, preparing: 'Preparing the payment page…', updating: 'The bank has answered, updating the order…',
    processing: 'The bank is processing your payment. There is no need to pay again.', review: 'The payment is taking longer than usual. We are looking into it.',
    declined: (until: string) => `You can try one more time until ${until}. If that fails too, the order will close.`, retry: 'Try again',
    cancelled: 'The order is cancelled.',
    cancel: 'Cancel order', cancelTitle: 'Cancel this order?', cancelText: 'If you are paying right now, the money will return to your card.',
    cancelConfirm: 'Yes, cancel it', cancelDone: 'Order cancelled', refunded: (sum: string) => `We have refunded ${sum}.`,
    refunds: 'Refunds', refundKind: {
      requested: 'At your request', order_cancelled: 'Order cancelled', extra_payment: 'Extra payment', amount_mismatch: 'Wrong amount',
    },
    refundStatus: { PENDING: 'On its way', SUCCEEDED: 'Refunded', FAILED: 'Failed' },
  },
  failure: {
    card_declined: 'The bank declined the card.', insufficient_funds: 'There is not enough money on the card.',
    authentication_failed: 'The bank code was wrong.', expired: 'The time to pay is up.',
    gateway_unavailable: 'The payment system did not answer.', amount_mismatch: 'The bank charged a wrong amount, and we are returning it.',
  } as Record<string, string>,
  errors: {
    unknown: 'Something broke. Refresh the page.', email: 'Check the email address: there seems to be a typo.',
    password: 'The password needs at least 8 characters and must not be too long.', validation: 'Check what you entered and try again.',
    tooMany: (seconds: number) => `Too many attempts. Try again in ${seconds} s.`,
    photo: 'We could not open this photo. Try another one, up to 25 megapixels.',
    unavailable: 'The shop is not responding. Try again in a minute.',
    byCode: {
      network_error: 'No connection to the shop. Check your internet and try again.',
      invalid_credentials: 'Wrong email or password.', email_taken: 'This email already has an account. Sign in with it.',
      photo_too_large: 'The photo is larger than 5 MB.', photo_not_supported: 'Choose a JPEG, PNG or WebP photo.',
      review_exists: 'You have already reviewed this drink.', purchase_required: 'Only people who bought this drink can review it.',
      order_not_cancellable: 'The order is already paid or closed and cannot be cancelled.',
      payment_not_retryable: 'This order can no longer be paid.',
    } as Record<string, string>,
  },
}

export type Dictionary = typeof en
