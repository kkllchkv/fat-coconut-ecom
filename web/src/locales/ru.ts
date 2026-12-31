// Все тексты интерфейса. Компоненты берут их через useI18n.
export const ru = {
  nav: { menu: 'Основное меню', orders: 'Заказы', cart: 'Корзина', login: 'Войти', logout: 'Выйти' },
  common: {
    loading: 'Загружаем…', retry: 'Повторить', close: 'Закрыть', cancel: 'Не сейчас',
    notFound: 'Такой страницы нет', openCatalog: 'Открыть каталог', total: 'Итого',
  },
  auth: {
    login: 'Вход', register: 'Регистрация', email: 'Email', password: 'Пароль', passwordHint: 'От 8 символов',
    signIn: 'Войти', signUp: 'Зарегистрироваться', noAccount: 'Ещё нет аккаунта?', haveAccount: 'Уже есть аккаунт?',
    toRegister: 'Зарегистрируйтесь', toLogin: 'Войдите',
  },
  catalog: {
    title: 'Толстый кокос.', subtitle: 'Тонкий вкус.', loading: 'Загружаем напитки…',
    volume: (ml: number) => `${ml} мл`, soldOut: 'закончился', left: (n: number) => `осталось ${n}`,
    add: 'В корзину', addNamed: (name: string) => `В корзину: ${name}`,
    quantity: (name: string) => `Количество: ${name}`, less: 'Убрать одну', more: 'Добавить одну',
  },
  cart: {
    title: 'Корзина', empty: 'В корзине пусто', choose: 'Выбрать напиток', loading: 'Загружаем корзину…',
    product: 'Товар', soldOut: 'Закончился', left: (n: number) => `Осталось ${n}`,
    shortage: (name: string, n: number) => `${name}: осталось ${n}. Уменьшите количество.`,
    remove: 'Удалить', removeNamed: (name: string) => `Удалить: ${name}`,
    checkout: 'Оформить заказ', checkoutLogin: 'Войти и оформить', busy: 'Оформляем…',
  },
  orders: { title: 'Заказы', empty: 'Заказов пока нет', loading: 'Загружаем заказы…', more: 'Показать ещё' },
  status: {
    PENDING_PAYMENT: 'Ждёт оплаты', PAID: 'Оплачен', PAYMENT_FAILED: 'Не оплачен',
    CANCELLED: 'Отменён', PARTIALLY_REFUNDED: 'Возвращён частично', REFUNDED: 'Деньги возвращены',
  },
  order: {
    title: (id: string) => `Заказ ${id}`, notFound: 'Такого заказа нет', mine: 'Мои заказы', loading: 'Загружаем заказ…',
    line: (name: string, n: number) => `${name}, ${n} шт.`,
    paid: 'Спасибо! Кокосы уже собираются.', failed: 'Оплата не прошла.', notCharged: 'Деньги не списаны.',
    again: 'Собрать новый заказ', payHint: 'Если вы уже заплатили, статус обновится сам.',
    pay: (sum: string) => `Оплатить ${sum}`, preparing: 'Готовим страницу оплаты…', updating: 'Получили ответ банка, обновляем заказ…',
    processing: 'Банк обрабатывает оплату. Повторно платить не нужно.', review: 'Оплата заняла больше времени, чем обычно. Мы уже разбираемся.',
    declined: (until: string) => `Можно попробовать ещё раз до ${until}.`, retry: 'Попробовать ещё раз',
    cancelled: 'Заказ отменён, товар вернулся на склад.',
    cancel: 'Отменить заказ', cancelTitle: 'Отменить заказ?', cancelText: 'Товар вернётся на склад. Если вы уже платите, деньги вернутся на карту.',
    cancelConfirm: 'Да, отменить', cancelDone: 'Заказ отменён', refunded: (sum: string) => `Вернули ${sum}.`,
    refunds: 'Возвраты', refundKind: {
      requested: 'По обращению', order_cancelled: 'Отмена заказа', extra_payment: 'Лишняя оплата', amount_mismatch: 'Неверная сумма',
    },
    refundStatus: { PENDING: 'В пути', SUCCEEDED: 'Возвращено', FAILED: 'Не прошёл' },
  },
  failure: {
    card_declined: 'Банк отклонил карту.', insufficient_funds: 'На карте не хватило денег.',
    authentication_failed: 'Код банка введён неверно.', expired: 'Время на оплату вышло.',
    gateway_unavailable: 'Платёжная система не ответила.', amount_mismatch: 'Банк списал неверную сумму, мы её возвращаем.',
  } as Record<string, string>,
  errors: {
    unknown: 'Что-то сломалось. Обновите страницу.', email: 'Проверьте email: похоже, в нём опечатка.',
    password: 'Пароль должен быть от 8 символов и не слишком длинным.', validation: 'Проверьте данные и попробуйте ещё раз.',
    unavailable: 'Магазин сейчас не отвечает. Попробуйте ещё раз через минуту.',
    byCode: {
      network_error: 'Нет связи с магазином. Проверьте интернет и попробуйте ещё раз.',
      invalid_credentials: 'Неверный email или пароль.', email_taken: 'Этот email уже зарегистрирован. Войдите с ним.',
      order_not_cancellable: 'Заказ уже оплачен или закрыт, отменить его нельзя.',
      payment_not_retryable: 'Оплатить этот заказ больше нельзя.',
    } as Record<string, string>,
  },
}

export type Dictionary = typeof ru
