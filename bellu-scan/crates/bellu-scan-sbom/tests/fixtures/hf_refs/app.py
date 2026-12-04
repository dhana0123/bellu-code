from transformers import AutoModel, pipeline
from huggingface_hub import hf_hub_download, snapshot_download

m = AutoModel.from_pretrained("bert-base/uncased")
p = AutoModel.from_pretrained(
    "meta-llama/Llama-2-7b-hf", revision="0123456789abcdef0123456789abcdef01234567"
)
g = pipeline("text-generation", model='mistralai/Mistral-7B-v0.1')
local = AutoModel.from_pretrained("./checkpoints/run1")
bare = AutoModel.from_pretrained("gpt2")
f = hf_hub_download(repo_id="org/weights", filename="x.bin")
d = snapshot_download("org/dataset", repo_type="dataset")
# docs: https://huggingface.co/google/flan-t5-base/resolve/main/config.json
# https://huggingface.co/datasets/org/data and hf://org/other-model
