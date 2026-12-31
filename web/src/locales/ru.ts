// Все тексты интерфейса. Компоненты берут их через useI18n.
export const ru = {
  nav: { menu: 'Основное меню', orders: 'Заказы', gift: 'Подарок', cart: 'Корзина', login: 'Войти', logout: 'Выйти', admin: 'Admin' },
  common: {
    loading: 'Загружаем…', retry: 'Повторить', close: 'Закрыть', cancel: 'Не сейчас', undo: 'Вернуть',
    notFound: 'Такой страницы нет', openCatalog: 'Открыть каталог', total: 'Итого',
  },
  auth: {
    login: 'Вход', register: 'Регистрация', email: 'Email', password: 'Пароль', passwordHint: 'От 8 символов',
    signIn: 'Войти', signUp: 'Зарегистрироваться', noAccount: 'Ещё нет аккаунта?', haveAccount: 'Уже есть аккаунт?',
    toRegister: 'Зарегистрируйтесь', toLogin: 'Войдите',
  },
  password: {
    forgot: 'Забыли пароль?', send: 'Прислать ссылку', back: 'Вернуться ко входу', reset: 'Новый пароль', new: 'Новый пароль', save: 'Сохранить пароль',
    sent: (email: string) => `Если ${email} зарегистрирован, мы отправили на него ссылку. Она действует 15 минут.`,
    expired: 'Ссылка уже использована или устарела.', again: 'Запросить новую', changed: 'Пароль изменён. Войдите с новым.',
  },
  catalog: {
    title: 'Толстый кокос.', subtitle: 'Тонкий вкус.', loading: 'Загружаем напитки…',
    volume: (ml: number) => `${ml} мл`, soldOut: 'закончился', left: (n: number) => `осталось ${n}`,
    details: (name: string) => `Подробнее: ${name}`,
    add: 'В корзину', addNamed: (name: string) => `В корзину: ${name}`,
    quantity: (name: string) => `Количество: ${name}`, less: 'Убрать одну', more: 'Добавить одну',
  },
  review: {
    title: 'Отзывы', empty: 'Отзывов пока нет', rating: 'Оценка', stars: (n: number) => `${n} из 5`, average: (n: string) => `Средняя оценка ${n} из 5,`,
    count: (n: number) => `Отзывов: ${n}`, text: 'Расскажите, как вам напиток', photo: 'Перетащите фотографию или нажмите, чтобы выбрать',
    photoAlt: 'Фотография из отзыва', photoRemove: 'Убрать фотографию', send: 'Оставить отзыв', sending: 'Отправляем…', chooseRating: 'Поставьте оценку.',
    saved: 'Спасибо за отзыв', remove: 'Удалить отзыв', removed: 'Отзыв удалён', write: 'Оставить отзыв',
  },
  kind: { pure: 'Чистая', fruit: 'С соком', sparkling: 'Газированная', dessert: 'Десертная' },
  filters: {
    title: 'Фильтры', search: 'Найти напиток', suggestions: 'Подсказки', kind: 'Вид', inStock: 'В наличии', price: 'Цена',
    priceFrom: 'Цена от', priceTo: 'Цена до', sort: 'Порядок', reset: 'Сбросить фильтры',
    found: (n: number) => (n === 0 ? 'Ничего не нашлось' : `Нашлось: ${n}`),
  },
  sort: { '': 'Сначала подходящие', price_asc: 'Сначала дешевле', price_desc: 'Сначала дороже', name: 'По названию' },
  gift: {
    link: 'Собрать подарочный набор', title: 'Подарочный набор', edit: 'Изменить набор', name: (n: number) => `Подарочный набор на ${n}`,
    hint: 'Перетащите бутылки в коробку или просто нажимайте на них.', shelf: 'Напитки', box: 'Коробка', size: 'Коробка',
    sizeOption: (n: number, price: string) => `На ${n}, ${price}`, message: 'Открытка', slot: (n: number) => `Ячейка ${n}`,
    add: (name: string) => `Положить в коробку: ${name}`, noRoom: 'В коробке больше нет места',
    removed: (name: string) => `Убрали: ${name}`, shrunk: (n: number) => `Не поместилось бутылок: ${n}`,
    left: (n: number) => `Осталось положить: ${n}`, tooMany: (n: number) => `В заказе уже ${n} набора`,
    save: 'Сохранить', saved: 'Набор изменён', added: 'Набор в корзине',
    instructions: 'Пробел поднимает бутылку, стрелки переносят её по ячейкам, пробел кладёт, Escape отменяет. Enter кладёт в первую свободную ячейку.',
    lifted: (name: string) => `Подняли: ${name}`, outside: 'Вне коробки', dropped: (place: string) => `Положили. ${place}`, cancelled: 'Перенос отменён',
  },
  promo: {
    label: 'Промокод', apply: 'Применить', without: 'Без промокода', applied: (code: string) => `Промокод ${code} применён.`,
    minAmount: (sum: string) => `Код действует для заказа от ${sum}.`,
    reason: {
      unknown: 'Такого промокода нет.', expired: 'Промокод уже закончился.', exhausted: 'Этим промокодом уже воспользовались максимальное число раз.',
      already_used: 'Вы уже применяли этот промокод.', min_amount: 'Сумма заказа мала для этого промокода.',
    } as Record<string, string>,
  },
  cart: {
    title: 'Корзина', empty: 'В корзине пусто', choose: 'Выбрать напиток', loading: 'Загружаем корзину…',
    product: 'Товар', edit: 'Изменить', subtotal: 'Товары', discount: 'Скидка', removed: (name: string) => `Убрали: ${name}`,
    priceChanged: (sum: string) => `Цены изменились. Теперь заказ стоит ${sum}, проверьте корзину.`,
    shortage: (name: string, n: number) => `${name}: на складе осталось ${n}. Уменьшите количество.`,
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
    tooMany: (seconds: number) => `Слишком много попыток. Попробуйте снова через ${seconds} с.`,
    photo: 'Не получилось открыть фотографию. Попробуйте другую, до 25 мегапикселей.',
    unavailable: 'Магазин сейчас не отвечает. Попробуйте ещё раз через минуту.',
    byCode: {
      network_error: 'Нет связи с магазином. Проверьте интернет и попробуйте ещё раз.',
      invalid_credentials: 'Неверный email или пароль.', email_taken: 'Этот email уже зарегистрирован. Войдите с ним.',
      photo_too_large: 'Фотография больше 5 МБ.', photo_not_supported: 'Подойдёт фотография в формате JPEG, PNG или WebP.',
      review_exists: 'Вы уже писали об этом напитке.', purchase_required: 'Отзыв может оставить тот, кто купил этот напиток.',
      order_not_cancellable: 'Заказ уже оплачен или закрыт, отменить его нельзя.',
      payment_not_retryable: 'Оплатить этот заказ больше нельзя.',
    } as Record<string, string>,
  },
}

export type Dictionary = typeof ru
