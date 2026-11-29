(function () {
  var form = document.getElementById("order-form");
  if (!form) return;
  form.addEventListener("submit", function () {
    var direction = document.getElementById("direction");
    var task = document.getElementById("task");
    if (!direction || !task) return;
    var label = direction.options[direction.selectedIndex].text;
    var prefix = "[Направление: " + label + "] ";
    if (task.value.indexOf("[Направление:") === 0) return;
    var next = prefix + task.value;
    task.value = next.length > 2000 ? next.slice(0, 2000) : next;
  });
})();
