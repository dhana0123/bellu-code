# Fixture: names and values that must not be reported (zero findings).
author = "abcdefghijklmnopqrstuvwxyz012345"
tokenizer = "Zk3mQ9vT1xLp7RwB4nYc2HsD8fGj6AeU"
api_key = os.getenv("SERVICE_API_KEY")
api_key = "${API_KEY_FROM_CI_SECRET_STORE}"
client_secret = "{{ client_secret_value_from_vault }}"
api_key = ""
api_key = "admin:admin"
api_key = "your_api_key_here"
secret_key = "xxxxxxxxxxxxxxxxxxxxxxxx"
