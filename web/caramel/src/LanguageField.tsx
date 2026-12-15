import { tr, german } from "./language";
export function LanguageField() {
  return (
    <label>
      {tr("Interface language")}
      <select name="ui" defaultValue={german ? "de" : "en"}>
        <option value="en">English</option>
        <option value="de">Deutsch</option>
      </select>
    </label>
  );
}
export function storeLanguage(form: FormData) {
  localStorage.setItem("caramel.ui", form.get("ui") === "de" ? "de" : "en");
}
