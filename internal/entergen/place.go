package entergen

import "strconv"

// placeListText 风水宝地位号 → 玩家属性 CurPlaceList 的线上串（"" 无 / "1" 山 / "2" 水 /
// "3" 洞 / "4" 林 / "5" 雪 / "6" 市；rolestate.CurPlace）。只有 0x0D 物化帧带这一项，且非 0
// 才带——官服 36 份流里带 CurPlaceList 的只有 0x0D（… → CurLevel → CurFillValue →
// TotalFillValue → CurPlaceList → …）与单属性 0x10 帧，多值 0x10 帧一律不带，所以人物数据批
// 里不加（fssoloworld/place.go）。
func placeListText(place int32) string {
	if place <= 0 {
		return ""
	}
	return strconv.Itoa(int(place))
}
