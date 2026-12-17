-- Only this embedded program is executed. The build and item travel as data
-- through stdin, including when a pasted item contains quotes or newlines.
local size = assert(tonumber(io.read("*l")))
local xml = assert(io.read(size))
local count = assert(tonumber(io.read("*l")))
assert(count >= 1 and count <= 4)
local replacements = {}
for i = 1, count do
    local slot = assert(io.read("*l"))
    local bytes = assert(tonumber(io.read("*l")))
    replacements[i] = {slot = slot, text = assert(io.read(bytes))}
end
package.path = "../runtime/lua/?.lua;../runtime/lua/?/init.lua;" .. package.path
package.cpath = package.cpath .. ";../runtime/?.dll"
-- Recent LuaJIT releases expect #! instead of PoB's #@ launcher markers.
local original = dofile
function dofile(path)
    if path ~= "Launch.lua" and path ~= "HeadlessWrapper.lua" then return original(path) end
    local f = assert(io.open(path, "rb"))
    local src = f:read("*a"):gsub("^#@", "--")
    f:close()
    return assert(loadstring(src, "@" .. path))()
end
dofile("HeadlessWrapper.lua")
loadBuildFromXML(xml, "Pricerth")
assert(build.buildName == "Pricerth" and not __mainObject__.promptMsg)
local tab = build.itemsTab
local function snapshot()
    build.calcsTab:BuildOutput()
    local t = {}
    for key, n in pairs(build.calcsTab.mainOutput) do
        if type(n) == "number" then t[key] = n end
    end
    return t
end
local before = snapshot()
local equipped, changed = {}, {}
for k, s in pairs(tab.slots) do equipped[k] = s.selItemId end
for _, replacement in ipairs(replacements) do
    local slot = replacement.slot
    if slot:match("^Weapon ") then
        local set = tab.activeItemSet.weaponSet or (tab.activeItemSet.useSecondWeaponSet and 2 or 1)
        if set == 2 then slot = slot .. " Swap" elseif set == 3 then slot = slot .. " Set 3" end
    end
    local item = new("Item"):Item(replacement.text)
    assert(item.base and tab.slots[slot] and not changed[slot])
    assert(tab:IsItemValidForSlot(item, slot, tab.activeItemSet))
    tab:AddItem(item, true)
    tab.slots[slot]:SetSelItemId(item.id)
    changed[slot] = item
    tab:PopulateSlots()
end
local after = snapshot()
for slot, item in pairs(changed) do
    assert(tab.slots[slot].selItemId == item.id)
    assert(tab:IsItemValidForSlot(item, slot, tab.activeItemSet))
end
for k, id in pairs(equipped) do
    if not changed[k] and tab.slots[k].selItemId ~= id then error("another slot changed") end
end
for k, n in pairs(before) do
    if after[k] then print("PRICERTH", k, n, after[k]) end
end
for _, item in pairs(changed) do
    for _, lines in ipairs({item.explicitModLines or {}, item.implicitModLines or {}, item.enchantModLines or {}, item.runeModLines or {}}) do
        for _, m in ipairs(lines) do
            if m.extra or not m.modList then print("PRICERTH_PARTIAL") end
        end
    end
end
print("PRICERTH_END")
