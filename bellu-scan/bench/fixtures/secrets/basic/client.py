import os

# stripe-style live key committed by mistake (fake value)
STRIPE_KEY = "sk_live_4eC39HqLyjWDarjtT1zdp7dcQ2vN8mXa"
SLACK = "xoxb-263594206564-7841029356128-Qm4rT8vLz2NcXe6YpAk1BdWu"

def region():
    return os.environ.get("AWS_REGION", "us-east-1")
