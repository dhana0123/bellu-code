from util import normalize


class Account:
    def __init__(self, amount):
        self.amount = normalize(amount)

    def balance(self):
        return self.amount
