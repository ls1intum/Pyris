package slides

import "slices"

func reconcileDisplayNumbers(raw []int) []int {
	read := make([]int, 0, len(raw))
	counts := make(map[int]int)
	var offsets []int
	for i, number := range raw {
		if number <= 0 {
			continue
		}
		read = append(read, i)
		offset := number - i - 1
		if counts[offset] == 0 {
			offsets = append(offsets, offset)
		}
		counts[offset]++
	}
	offset, count := 0, 0
	for _, candidate := range offsets {
		if counts[candidate] > count {
			offset, count = candidate, counts[candidate]
		}
	}
	result := make([]int, len(raw))
	for i, number := range raw {
		switch {
		case count*2 > len(read):
			snapped := i + 1 + offset
			if snapped <= 0 {
				snapped = -1
			}
			result[i] = snapped
		case number > 0:
			result[i] = number
		default:
			position, _ := slices.BinarySearch(read, i)
			replacement := i + 1 + offset
			if position > 0 && position < len(read) {
				left, right := read[position-1], read[position]
				if raw[right]-raw[left] == right-left {
					replacement = raw[left] + i - left
				}
			}
			if replacement <= 0 {
				replacement = i + 1
			}
			result[i] = replacement
		}
	}
	return result
}
