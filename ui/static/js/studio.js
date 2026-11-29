(function () {
  var engine = document.getElementById("engine");
  var model = document.getElementById("model");
  var keyField = document.getElementById("xai-key");
  var picks = document.querySelectorAll(".engine-pick");
  if (!engine || !model) return;

  var models = {
    ollama: ["qwen-2.5-72b-instruct", "llama-3.3-70b", "deepseek-r1-32b"],
    xai: ["grok-3", "grok-3-mini"]
  };

  function fillModels(mode) {
    var current = model.value;
    var list = models[mode] || models.ollama;
    model.replaceChildren();
    list.forEach(function (name) {
      var option = document.createElement("option");
      option.value = name;
      option.textContent = name;
      if (name === current) option.selected = true;
      model.appendChild(option);
    });
    if (list.indexOf(model.value) === -1) model.value = list[0];
  }

  function apply(mode) {
    if (mode !== "xai") mode = "ollama";
    engine.value = mode;
    var external = mode === "xai";
    if (keyField) {
      keyField.hidden = !external;
      var input = keyField.querySelector("input");
      if (input) input.disabled = !external;
    }
    picks.forEach(function (card) {
      var on = card.getAttribute("data-engine") === mode;
      card.classList.toggle("is-selected", on);
      card.setAttribute("aria-pressed", on ? "true" : "false");
    });
    fillModels(mode);
  }

  picks.forEach(function (card) {
    card.addEventListener("click", function () {
      apply(card.getAttribute("data-engine"));
    });
  });
  engine.addEventListener("change", function () {
    apply(engine.value);
  });
  apply(engine.value);
})();
