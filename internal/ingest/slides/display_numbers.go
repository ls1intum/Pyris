package slides

import "slices"

func reconcileDisplayNumbers(recognized []int) []int {
	recognizedAt := make([]int, 0, len(recognized))
	offsetCounts := make(map[int]int)
	var offsets []int
	for index, number := range recognized {
		if number <= 0 {
			continue
		}
		recognizedAt = append(recognizedAt, index)
		offset := number - index - 1
		if offsetCounts[offset] == 0 {
			offsets = append(offsets, offset)
		}
		offsetCounts[offset]++
	}
	offset, count := 0, 0
	for _, candidate := range offsets {
		if offsetCounts[candidate] > count {
			offset, count = candidate, offsetCounts[candidate]
		}
	}
	result := make([]int, len(recognized))
	for index, number := range recognized {
		switch {
		case count*2 > len(recognizedAt):
			snapped := index + 1 + offset
			if snapped <= 0 {
				snapped = -1
			}
			result[index] = snapped
		case number > 0:
			result[index] = number
		default:
			position, _ := slices.BinarySearch(recognizedAt, index)
			replacement := index + 1 + offset
			if position > 0 && position < len(recognizedAt) {
				left, right := recognizedAt[position-1], recognizedAt[position]
				if recognized[right]-recognized[left] == right-left {
					replacement = recognized[left] + index - left
				}
			}
			if replacement <= 0 {
				replacement = index + 1
			}
			result[index] = replacement
		}
	}
	return result
}
