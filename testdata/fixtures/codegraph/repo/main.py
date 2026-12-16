from util import helper
from models import Account


def run(amount):
    account = Account(amount)
    return helper(account.balance())
